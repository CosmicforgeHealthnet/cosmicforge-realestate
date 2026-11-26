# Business Operations: Annex D.25 assisted migration and D.37 multi-currency display closure

Scope: `services/business-operations-service`, migration `00041_migration_currency_closure.sql` (additive). This document covers what the specification (CosmicForge Business Property Operations v1.0) requires for D.25 and D.37, what was implemented, how it was designed, the tests and their results, and what remains external.

## 1. Requirements

**D.25 Accessibility, Assisted Migration and Business Closure.** Tables `migration_jobs`, `migration_errors`, `organisation_change_cases`, `closure_cases`. APIs `/migrations`, `/business-changes`, `/closure`. Event `migration.completed.v1`, `business.closure.updated.v1`. Acceptance: "Resumable imports, M&A/name/beneficial-owner changes and record continuity." §4: "Bulk import is asynchronous, resumable and idempotent with preview, validation report, dedupe and rollback plan." §19: resumable bulk migration jobs. §9: a reservation source may be an imported legacy booking. §22: inventory fencing.

**D.37 Enterprise Tax, Currency and Fiscal Controls.** Tables `tax_profiles`, `tax_rules`, `currency_policies`, `fx_rate_refs`, `fiscal_periods`. APIs `/tax`, `/currency`, `/fiscal-periods`. Event `fiscal.policy.updated.v1`. Acceptance: "Jurisdictional policy packs and price display/settlement consistency." §7: every price is `amount_minor` plus `currency`, tax/fee display follows policy, and an accepted reservation stores immutable price, policy and rate snapshots.

## 2. Starting state

* Assisted migration only covered inventory and portfolio data (`inventory_import_jobs`). Legacy PMS guests, stays, reservations and financial history could not be imported.
* `fx_rate_refs` (SPOT, SETTLEMENT and DISPLAY rates, source-backed, at most 7 days fresh, superseded on activation, marked STALE by a worker) were recorded but never applied to prices. Every price was single-currency.
* Business changes recorded name changes. A representative change was approved but not applied, and merger/acquisition, beneficial-owner and registered-address changes left no continuity record. Closure was blocked by tenancies, deposits, reservations, obligations and disputes, but not by financial exceptions, unsettled remittances or running migrations.

## 3. What was implemented

### 3.1 D.25 assisted legacy migration

New tables (00041):

| Table | Purpose |
|---|---|
| `migration_jobs` | One job per property, import family and source system. Holds status, durable checkpoint, `allow_partial`, `records_digest`, the approval for live bookings, the initiator's account/membership/session, the lease and the version. |
| `migration_records` | One minimised payload per row, with status `VALID/INVALID/DUPLICATE/ACCEPTED/REJECTED/ROLLED_BACK/ROLLBACK_BLOCKED`, target and target version, error code and reconciliation detail. |
| `migration_errors` | Per-row errors for the `VALIDATION`, `EXECUTION` and `ROLLBACK` phases. Append-only: an immutability trigger blocks changes and the runtime grants revoke UPDATE/DELETE. |
| `migration_source_keys` | Primary key `(organisation, family, source_system, source_id)` mapped to the target. Provides idempotent re-import and stops two concurrent jobs creating the same record. |
| `migration_history_records` | Read-only legacy history: past stays, folio/financial-history references and obligation references. `financial_authority` is constrained to `'INFORMATIONAL_ONLY'`. UPDATE is always refused. DELETE works only inside an audited rollback (`business.migration_rollback` transaction setting). TRUNCATE is refused. |

Import families (provider-neutral JSON or CSV, at most 1 MiB and 1000 rows, no URL fetching):

* **GUEST_HISTORY**: `display_name`, `language`, a mandatory `lawful_basis_reference`, and optional consent purposes with evidence and capture time. Guests are created exactly as `POST /guests` does: encrypted profile, property scope, CRM history and event. The identity link uses `LEGACY` plus the hashed `system:source_id`, so imported reservations bind through the canonical CRM identity check.
* **RESERVATION_HISTORY**: finished stays only (`date_to` must be on or before the property-local date), with status COMPLETED/CANCELLED/NO_SHOW, an optional guest link and an optional informational amount. Stored as history. They never touch inventory or reservations.
* **ACTIVE_RESERVATIONS**: future stays that have not started. Each row goes through the canonical path: `calculateQuote` with a stock check, then `price_quotes`, then `createReservationTx`, which places the hold and commits stock through the normal fencing. The reservation is source `LEGACY` and state `CONFIRMED` under a guarantee responsibility (`PAY_AT_PROPERTY`, `CORPORATE_CREDIT` or `CHANNEL_COLLECT`), so its financial state is `APPROVED_GUARANTEE`. It is never paid or verified. `PLATFORM_COLLECT` is rejected because it would expire unpaid or imply a collection. A stock conflict makes the row `REJECTED`; the system never overbooks. If a legacy currency is declared and differs from the rate plan's currency, the row fails with `CURRENCY_MISMATCH`. The legacy amount is kept for reference, and the reconciliation lists differences between the legacy and canonical prices.
* **FOLIO_HISTORY_REFERENCES**: external reference, kind (CHARGE/PAYMENT/REFUND/ADJUSTMENT/TAX/DEPOSIT), amount and currency, and date. It may link to an imported stay or reservation. These are informational references only.
* **OBLIGATION_REFERENCES**: contract, corporate agreement, deposit held, payable or receivable references with counterparty, external reference, optional amount and dates. Informational only.

**Ledger boundary.** Importing financial history never creates `financial_obligations`, folios, folio items, `reservation_financial_requests`, collections, refunds or settlements. Importing a ledger belongs to Payment Service. Business keeps references only, and the reconciliation report says so (`financial_authority: INFORMATIONAL_ONLY`, `ledger_postings_created: 0`, `ledger_authority: payment-service`).

**Data minimisation.** Fields whose names indicate payment-card data (card number, PAN, CVV/CVC, expiry, IBAN, bank account) or government identity numbers (passport, national ID, NIN, BVN, SSN, tax ID, driver's licence, ID number) are rejected. For CSV the whole upload is refused (`PROHIBITED_*`); for JSON the row is rejected. Their values are never stored. Any allowed text value containing a Luhn-valid 13–19 digit number is rejected as card data. Unknown fields are rejected as well (`UNKNOWN_FIELD`/`UNKNOWN_COLUMN`).

**Lifecycle and API.** All routes need `imports:read` or `imports:write` at property scope, consistent with the existing import routes, plus the family capability: `guests:write`, `reservations:write`, `folios:write` or `finance:write`. Mutations use Idempotency-Key and recent MFA.

| Route | Behaviour |
|---|---|
| `POST /migrations/preview` | Dry run. Validation runs in a transaction that is always rolled back, so nothing is persisted, not even an idempotency record. Returns per-row status and errors, duplicates, `records_digest` and the rollback plan. |
| `POST /migrations` | Creates a validated `PREVIEW_READY` job with records and `VALIDATION` errors. Nothing is imported yet. |
| `POST /migrations/{id}/commit` | Moves the job to `RUNNING`. Invalid rows need `allow_partial`. **ACTIVE_RESERVATIONS** also needs an independent `COMMERCIAL_MIGRATION_COMMIT` approval (`reservations:approve`, MFA, separation of duties) bound to `{migration_job_id, family, records_digest}`. That approval replaces the per-booking guarantee/create approvals, using an in-process field `reservations.Create.MigrationJobID` (`json:"-"`, so it cannot be set from a request). Every other reservation gate still applies: allowed sources, allowed guarantees, maximum guarantee, risk policy and stock. |
| `POST /migrations/{id}/pause\|resume\|cancel` | Versioned lifecycle changes. Resume continues after the durable checkpoint with the current initiator. |
| `ProcessMigrationJobs` (worker loop) | Claims one RUNNING job under an organisation lock with SKIP LOCKED. It re-checks that the initiator's session, membership and capabilities are still live (otherwise `PAUSED` with `INITIATOR_AUTHORITY_UNAVAILABLE`). It then runs at most N rows after the checkpoint, each in its own savepoint, and commits the rows and the new checkpoint together. An interrupted run commits nothing, so the next run resumes from the last checkpoint. Source identity is checked again at execution: a row that loses a race becomes `DUPLICATE`. A row failure without `allow_partial` pauses the job (`ROW_FAILURE_REQUIRES_PARTIAL_REVIEW`). On completion the job becomes `COMPLETED` or `COMPLETED_WITH_ERRORS` and `migration.completed.v1` is published through the outbox with the reconciliation as its snapshot. |
| `GET /migrations`, `/{id}`, `/{id}/records`, `/{id}/errors`, `/{id}/reconciliation` | Tenant-isolated reads; another organisation gets 404. The reconciliation counts rows received, pending, invalid, accepted, rejected, duplicate, rolled back and rollback-blocked, plus a `balanced` flag, informational reference totals by currency, and legacy-versus-canonical price variances. |
| `POST /migrations/{id}/rollback` | Audited compensation in reverse row order, each row in its own savepoint. **Future reservations** are cancelled through `executeReservationRelease` and `reservationCommit` (stock released, reason recorded, `reservation.cancelled.v1`) only while unchanged since import and outside the cancellation-penalty window. **Guests** are archived and their legacy link revoked only while unchanged and not referenced by any reservation or history row; CRM history is kept. **History rows** are deleted only while no other row references them. Anything else becomes `ROLLBACK_BLOCKED` with a `ROLLBACK` error. Rolled-back source keys can be imported again, except guests, which keep their identity link and return `SOURCE_PREVIOUSLY_ROLLED_BACK`. |

### 3.2 D.25 business changes and closure (gaps fixed)

* **Representative change is now applied.** On APPLY, after the Verification reference and independent approval, Business checks the Verification representative-authority assertion for `new_representative_account_id` and `verification_case_id` (now required when the change is created). This is the same check the direct handover uses. Business then requires an active successor membership, updates `organisations.representative_account_id`, bumps `authorization_version` and notifies the successor. If no Verification assertion is available the change is not applied and returns 503; no external legal operation is claimed.
* **Record continuity.** Every applied change (name, beneficial owner, representative, registered address, merger, acquisition) appends one row to `organisation_identity_history` (append-only), with the previous and new value, Verification reference and approval. Merger and acquisition rows also record a continuity snapshot: `continuity_role`, records retained under the same organisation ID, and counts of open tenancies, reservations and obligations. Records are not moved to another organisation; that would require that organisation's own authorised operations.
* **Closure holds.** APPROVE and CLOSE are now also blocked (`CLOSURE_BLOCKED_FINANCIAL_HOLD`) by open financial exceptions, unsettled channel remittances (`EXPECTED/LATE/MISMATCH`) and RUNNING or PAUSED migrations. This is in addition to the existing tenancy, deposit, reservation, obligation and dispute blockers and the retention rule of at least one year.
* Fiscal period close now also refuses (`MIGRATION_RECONCILIATION_PENDING`) while a financial-history migration is RUNNING or PAUSED. The existing open-financial-exception rule is kept.

### 3.3 D.37 multi-currency display

* `currency_policies` gains `display_currencies` (distinct ISO codes, never the transaction currency), `display_fallback` (`REJECT` | `TRANSACTION_CURRENCY`) and `display_rounding` (`HALF_EVEN` default | `HALF_AWAY_FROM_ZERO`). Changes still go through `PUT /currency-policy` with the existing `COMMERCIAL_CURRENCY_POLICY_CHANGE` independent approval bound to the whole command. Missing, mismatched or tampered approvals are refused with 403.
* `POST /rate-quotes` and the internal Marketplace `POST /internal/v1/business-supply/channel-quotes` accept optional `currency` and `display_currency`:
  * If `currency` differs from the rate plan's transaction currency the request fails with 422 `CURRENCY_MISMATCH`. Nothing is converted.
  * The authoritative quote, including tax and fees, is always computed in the transaction currency. If the policy permits `display_currency`, the service looks up the **ACTIVE**, unexpired (`starts_at ≤ now < ends_at`), source-backed DISPLAY `fx_rate_ref` for the direct pair `transaction → display`. It then converts the exact transaction `amount_minor` and each component using `revenue.ConvertMinor`: exact `big.Rat` arithmetic, ISO 4217 minor units from the shared currency table, and only the final integer rounded. The quote gets `display_conversion` with the transaction amount and currency, display amount and precision, rate, rate ID and version, `source_reference`, as-of, expiry, rounding, policy ID and version, and basis `DISPLAY_ONLY_NOT_SETTLEMENT`. The quote expiry is capped at the rate's expiry.
  * If the display currency is not permitted: 422 `DISPLAY_CURRENCY_NOT_PERMITTED`. If the rate is missing, stale, recorded but not activated, or retracted: 422 `FX_RATE_UNAVAILABLE` under `REJECT`. Under `TRANSACTION_CURRENCY` the quote has no conversion and `display_fallback = FX_RATE_UNAVAILABLE_TRANSACTION_CURRENCY_ONLY`. Rates are never inverted, chained or invented.
* Settlement is never converted. The reservation `amount_minor`/`currency`, the financial group and the Payment requests keep using the transaction currency. Accepted rooms keep the conversion inside the immutable `reservation_price_snapshots` and room snapshot. It is also copied into `reservation_display_conversions` (immutability trigger, runtime UPDATE/DELETE revoked). Later rate changes do not alter accepted snapshots.
* **Tax consistency.** Tax profiles must already use the rate plan currency (`FISCAL_POLICY_INELIGIBLE` otherwise). Tax is applied in the transaction currency and display converts the tax-inclusive totals. Converted components are informational: each is rounded separately, and the converted total is the authoritative display figure.
* **Fiscal reporting.** `GET /fiscal-periods/{id}/currency-report` (`finance:read`) returns, for accepted price snapshots, line counts and amounts by transaction currency (including tax and fee components); the snapshotted display conversions grouped by pair, rate, source and rounding; imported legacy financial-history references (informational); and the unreconciled items that block close.
* **Availability.** `GET /availability` returns stock and eligibility but no price amounts, so it has nothing to convert. Display conversion applies wherever prices are produced, which is the quotes.

### 3.4 Contracts

* OpenAPI, Postman and `contracts/routes.json` regenerated: 1019 routes (12 `/migrations` routes plus the fiscal currency report). The API inventory now groups `/migrations` under Portfolio/property/authority and `/fiscal-periods` under Finance.
* New event schema `contracts/events/business/migration.completed.v1.schema.json`. The `migration.` prefix was added to the event generator.
* Database catalogue: `migration_jobs` and `migration_errors` are now real tables rather than equivalents of the inventory import tables. New tables are owned by `organisation` (migration and identity history) and `reservations` (display conversions). 429 decisions, 407 implemented tables.
* Runtime grants: `migration_errors`, `organisation_identity_history` and `reservation_display_conversions` are append-only. `migration_jobs`, `migration_records` and `migration_source_keys` cannot be deleted.
* SQLC models regenerated (`sqlc diff` is clean).

## 4. Tests (local real PostgreSQL 127.0.0.1:55440, embedded JetStream)

| Test | Covers | Result |
|---|---|---|
| `internal/revenue` `TestConvertMinorExactISOMinorUnitsAndRounding` | 2↔2, 2↔0, 0↔2, 2↔3, 3↔2 and 3↔0 decimal pairs; half-even and half-away-from-zero at, below and above .5; zero; long fractions | PASS |
| `internal/revenue` `TestConvertMinorRejectsUnsafeInputs` | zero or negative rates, exponent and fraction rate syntax, unknown rounding or currency, negative amount, overflow | PASS |
| `TestMigrationGuestHistoryDryRunMinimisationResumeDedupeIsolationAndRollback` | dry run writes nothing; card, PAN-in-text and national-ID rejection with nothing stored; CSV prohibited column; duplicate source IDs within one upload; commit needs partial acceptance; batch checkpoint; a cancelled worker commits nothing; pause/resume; exactly-once creation; consents; `migration.completed.v1`; reconciliation; idempotent re-import (all DUPLICATE, no new guests); a different source system is a distinct record; tenant isolation (404, empty list); rollback archives guests and is audited; `migration_errors` immutable | PASS |
| `TestMigrationHistoryAndFinancialReferencesAreInformationalAndRollbackRespectsReferences` | historical-only stays; guest link; invalid rows; folio and obligation references; no obligations, reservations, financial requests, holds or folios created; INFORMATIONAL_ONLY; history UPDATE and DELETE blocked outside rollback; fiscal currency report; fiscal close blocked by a paused financial-history migration and allowed after cancel; rollback blocked by a reference and allowed after the referencing job is rolled back; re-import after rollback | PASS |
| `TestMigrationActiveReservationsUseCanonicalPathFencingApprovalAndRollback` | PLATFORM_COLLECT, currency mismatch and started stays rejected; commit refused without, or with a wrongly bound, approval; capacity 1 with two rows gives one ACCEPTED and one REJECTED, calendar committed=1 (no oversell); LEGACY/CONFIRMED/APPROVED_GUARANTEE; bound to the imported guest; no collection or obligation; price variance 19000 vs 20000; guest rollback blocked by the reservation reference; reservation rollback cancels through the canonical path, releases stock and emits `reservation.cancelled.v1` | PASS |
| `TestDisplayCurrencyPolicyFXSnapshotStalenessMismatchAndFiscalReport` | display currency not permitted; currency mismatch; unapproved, tampered and invalid policy changes refused; missing rate; unactivated rate ignored; USD (2dp), KWD (3dp) and JPY (0dp) conversions with provenance; quote expiry capped; settlement amount and currency unchanged; display snapshot stored and immutable; a new rate supersedes the old one, new quotes change and the accepted snapshot does not; stale rate rejected; TRANSACTION_CURRENCY fallback after an approved policy change; fiscal report totals in transaction currency plus display | PASS |
| `TestDisplayConversionAppliesAfterTransactionCurrencyTax` | 7.5% exclusive tax computed in NGN, then the tax-inclusive total converted | PASS |
| `TestBusinessChangesApplyRepresentativeRecordContinuityAndClosureFinancialHolds` | representative change needs account and case IDs; not applied without the Verification assertion (503); applied with it; identity history; merger continuity snapshot; history immutable; closure blocked by an open financial exception | PASS |
| `TestOutboxMigrationFromEmptyDatabase` (updated to version 41) and the existing upgrade, route-parity and security tests | | see §5 |

Commands run: `go build ./... && go vet ./...` (OK), `sqlc generate`/`sqlc diff` (clean), and the five contract `--check`s (verified). The full module suite result is recorded in §5.

## 5. Full suite

`GOWORK=off CF_REQUIRE_INTEGRATION=1 go test -count=1 -timeout 60m ./...` on the local real PostgreSQL:

* Result: every unit package, `tests/unit` and all other `tests/integration` tests passed (integration package 2557 s), with one exception. `TestBusinessCRMGuestMergeApprovalConsentLegalHoldAndReversal` failed during fixture setup with `migrations failed: partial migration error (version:38): timeout: context deadline exceeded`: the disposable database's migration step timed out under the parallel load of the full run, before any test assertion ran.
* Re-run alone, together with the new D.25/D.37 tests, route/OpenAPI/Postman parity, `TestOutboxMigrationFromEmptyDatabase`, `TestAnnexDUpgradeFromPopulatedSchema37` and `TestAnnexDFXFreshnessOrganisationChangeAndClosureContinuity`: PASS.

## 6. Remaining external or out of scope

* **Live FX provider.** Rates are entered as source-backed `fx_rate_refs` and activated by a different person. No market-data feed is integrated. Settlement FX execution belongs to Payment Service.
* **Legacy-software connectors.** Import takes a provider-neutral JSON or CSV export. Opera, Cloudbeds, Mews and other specific connectors and file-transfer channels are not implemented.
* **Tax-law content.** Jurisdictional tax rules are approved `tax_profiles` supplied by the business. No statutory rates or tax law are included or invented.
* **Ledger and financial-history import.** Business stores only informational references. A real ledger or balance migration would be a Payment Service operation.
* **Representative authority.** Depends on Verification exposing representative assertions. Until it does, APPLY returns 503 (as the direct handover does). Beneficial owner and registered address are recorded as verified continuity facts; there is no organisation column for them, and registry filings are external.
* **Cross-organisation transfer** of records after a merger is not performed. Continuity is recorded under the surviving organisation ID.
* In-house stays, already started at import time, are not importable as active reservations: they need front-desk check-in. Their history can be imported once the stay has finished.
* Imported active reservations are priced by the current approved canonical rate plan and tax profile, so the guarantee amount is the canonical price. The legacy price is kept as a reference and any difference is reported for operator review.
* Currency-policy changes keep emitting the existing `rate_plan.changed.v1` with commercial history and audit. `fiscal.policy.updated.v1` continues to be emitted by the governed `fx_rate_refs` lifecycle.
* Migration numbering: this workstream adds `00041`. `00040` is added by a concurrent workstream; goose applies the gap without error, and `TestOutboxMigrationFromEmptyDatabase` expects head 41.
