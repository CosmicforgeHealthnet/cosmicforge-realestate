# CosmicForge Real Estate — final cross-service certification

* **Branch:** `staging`. Final SHA, CI run URLs and image digests: `REAL_ESTATE_FINAL_INTERNAL_BACKEND_CERTIFICATION.md`.
* **Supersedes** the journey levels in `business-operations-cross-domain-e2e-certification.md` (kept for history) and the "remaining items" of `cross-service-backend-final-closure.md`.
* "Process" (P) = real service binaries started as OS processes, an isolated PostgreSQL database per service, NATS JetStream, the real API Gateway and production service authentication. The only external party is a loopback Paystack double. Contract doubles are never counted as P.
* Platform note: the `tests/e2e` harness runs on Linux (CI). On Windows hosts notification-service deliberately refuses its dev capture file (symlink-safe opening is unavailable), so the cross-platform harness cannot start there; the owner harness (SMTP capture) can.

## 1. Integration matrix

Every row is a signed contract (`/internal/v1`, service JWT with audience and caller allow-list) or a JetStream event family with producer identity checks and `processed_events` deduplication.

| From → To | Contract | Auth / scope | Idempotency / versioning | Unknown outcome / readback | Evidence |
|---|---|---|---|---|---|
| BO → MP | business-supply receipts (listing, availability, quote, reservation status, collections, reviews, guest assertions) | signed, caller allow-list | Idempotency-Key; versions | readback via receipts | P flows 1–3; isolation E2E |
| MP → BO | channel quotes, holds, reservations | signed | idempotent source reference; inventory fencing | readback by reservation id | P flow 2; concurrent last-unit holds |
| BO → PAY | payment intents, collections, readback | signed | intent keys | readback; auto-confirm only on VERIFIED | P flow 2 |
| PAY ← provider (via GW) | signed Paystack webhook | provider HMAC | provider reference dedupe | readback | P flow 2 |
| AD → PAY | financial-policy put, read, deactivate, deactivation readback | signed (admin-service only) | Admin version id = Payment `policy_id`; approval id = `approval_ref` | ACTIVATION_PENDING_READBACK + sweep | P `TestAdminFinancialPolicyAuthoringAcrossServices` |
| BO → VER | KYB, `OPERATING_CAPACITY`, property authority with evidence | signed | case ids | refresh/readback | P every cross flow (onboarding) |
| BO → MED | metadata/download | signed | — | — | P onboarding uploads |
| BO → NOT | notifications | signed | request keys | — | P staff invitation capture |
| BO ↔ PM | Business mandates, delegated actions, revocation | signed + `manager.assignment.updated.v1` | assignment versions | live Business re-validation | P flow 5 |
| BO ↔ AR | work requests, quotes, completion | signed + events | — | Business verifies | P flows 4, 8 |
| BO ↔ PS | appointments, certification evidence | signed + events | — | Business approves | P flow 6 |
| BO ↔ AD | disputes, maker-checker decisions, restrictions | signed + events | — | authoritative outcome event | P flows 7–8 |
| IO → PM → IO | `manager.assignment.*` → `manager.mandate.responded.v1`, `manager.activity.recorded.v1` | producer identity; manager_domain and manager_ref binding | assignment_version, DB trigger against regression | owner use cases re-authorize | P `TestOwnerConsumedFamiliesLiveAcrossRealProducers` |
| IO → AR → IO | `maintenance.request.*` → `artisan.quote.submitted.v1`, `artisan.job.event_recorded.v1` | provider_ref binding; assigned-provider only | unique event_id | owner use cases re-authorize | P same test |
| IO → PS → IO | `owner.professional_appointment.updated.v1` → `professional.engagement.updated.v1` | professional_ref binding; Verification credential required for reports | — | owner use cases re-authorize | P same test |
| IO → MP → IO | `listing.*` → `marketplace.listing.reported.v1` | customer + live listing only | 24h dedupe per customer/listing/type | owner records report | P same test |
| PAY → IO | `finance.*` (stream `finance`) | producer identity | per-intent watermark | signed Core readback | I/P (existing); stream binding fixed this pass |
| BO → partners | outbound webhooks | HMAC-SHA256, SSRF-safe | stable delivery id; at-least-once | DELIVERED only on 2xx | I `TestPartnerWebhook*` (live partner endpoints external) |
| BO → CF Meet | Messaging v1.16.0 contexts | configuration-gated, fail-closed | opaque references | contexts stay `PENDING_AUTHORITY` | C `TestClientSpeaksPinnedCFMeetMessagingContract` (live activation external) |

## 2. Defects found and fixed in this pass

1. **Owner families 4–7 blocked.** Producers published Business-only events. Implemented owner-facing producer workflows and events in PM, AR, PS and MP (migrations PM/AR/PS 00003, MP 00005) with `domainkit.ConsumeFrom` upstream consumers.
2. **Stream layout.** `manager.mandate.responded.v1` fell outside property-manager's stream; property-manager now also owns `manager.mandate.>` and `manager.activity.>`.
3. **Owner professional consumer** targeted a non-existent stream `professional_services` (actual: `professional`).
4. **Overlapping streams.** Owner's `professional.appointment.updated.v1` overlapped professional-services' `professional.>`; renamed to `owner.professional_appointment.updated.v1` (no consumer existed). Owner `owner.*` families are now covered by `owner.>` only (JetStream also rejects overlap inside one stream).
5. **Owner payment consumer bound to stream `payment`**, which no service creates (payment-service owns `finance`): with a Payment URL configured the owner worker never became ready. Fixed; `TestConsumersBindToProducerOwnedStreams` guards every owner consumer.
6. **Financial policy seeding.** The E2E created Payment policy with the Admin signing identity. Replaced by the Admin maker-checker workflow; Payment gained an additive `supersedes_policy_id` and deactivation readback.
7. **D.37 event.** `fiscal.policy.updated.v1` was only emitted for FX references; now also for tax-profile and currency-policy versions.
8. **CI determinism.** API inventory paths used OS separators (Windows drift); E2E and Business module packages exceeded their `go test` timeouts after the new suites were added.

## 3. Real-process E2E inventory (Linux CI)

| Test | Subtests / journeys | Level |
|---|---|---|
| `TestCrossServiceCertificationFlows` | 1 publication → Marketplace discovery · 2 availability → hold → reservation → Payment → confirmation · 3 stay → verified review → reputation · 4 maintenance → artisan → verified completion · 5 manager mandate → delegated action → revocation · 6 professional appointment → certification evidence → milestone approval · 7 dispute → Admin maker-checker → outcome · 8 duplicates, broker outage, worker recovery, revoked permission. Payment policy now authored through Admin. | P |
| `TestCrossServiceTenantIsolationAndConcurrentInventory` (new) | second verified tenant denied every foreign read/mutation; marketplace/artisan/business/admin tokens rejected across domains; six concurrent Marketplace holds for the last unit → exactly one hold, late hold refused, foreign checkout unreadable; reservation invisible to other tenant | P |
| `TestAdminFinancialPolicyAuthoringAcrossServices` (new) | unauthorized actors; self- and stale-version approval rejected; Payment killed during activation → pending → reconciled ACTIVE; concurrent activators → one Payment record; supersession; revocation enforced by Payment | P |
| `TestOwnerConsumedFamiliesLiveAcrossRealProducers` (new) | mandate → accept → owner ACTIVE; activity → owner history; maintenance → quote; job events → owner job IN_PROGRESS; appointment → quote; customer report → owner REPORTED; duplicates, forged producer and wrong refs not applied; broker outage + owner worker crash applies once; owner revocation blocks the manager | P |
| `TestCrossPlatformBootsEveryOwningService`, `TestFoundationPlatformEndToEnd`, `TestMarketplaceBusinessSupplyContractRealProcess`, owner journeys (`TestOwner*`) | regression | P |

## 4. Specification §14 journey inventory (32 items)

| # | Journey | Highest level | Evidence |
|---|---|---|---|
| 1 | Business registration and verification | P | every cross E2E onboarding |
| 2 | Staff permissions and independent approvals | P | onboarding approver invitation; approvals in flows 1–7 |
| 3 | Property creation and authorized publication | P | flow 1 |
| 4 | Marketplace discovery | P | flow 1 |
| 5 | Availability, quote, hold, reservation | P | flow 2; concurrent holds |
| 6 | Payment collection and authoritative confirmation | P | flow 2 |
| 7 | Hotel check-in, stay, checkout, night audit | P (check-in/out) + I (night audit) | flow 3; PMS journey |
| 8 | Verified review and reputation | P | flow 3 |
| 9 | Residential rental and obligations | I + C (Payment double) | `TestAnnexDResidentialRentalLifecycleFromOfferToDepositRelease` |
| 10 | Commercial leasing | I | `TestAnnexDCommercialLOITermsLeaseServiceChargeLifecycle` |
| 11 | Land allocation and closing | I | `TestAnnexDLandTitleAllocationDueDiligenceAndClosingMilestones` |
| 12 | Sale and payment milestones | I + C | `TestAnnexDSaleOfferUnitHoldConditionsPaymentMilestonesClosing` |
| 13 | Off-plan and certified progress | I + P (certification evidence) | Annex D off-plan; flow 6 |
| 14 | Artisan maintenance execution | P | flows 4, 8 |
| 15 | Manager delegation and revocation | P | flow 5 |
| 16 | Professional appointments and evidence | P | flow 6 |
| 17 | Admin disputes and decisions | P | flow 7 |
| 18 | Individual Owner event families 4–7 | P | `TestOwnerConsumedFamiliesLiveAcrossRealProducers` |
| 19 | Partner credentials and rotation | I | `TestAnnexDPartnerAPIScopesRateLimitSandboxRotationAndRevocation` |
| 20 | Outbound partner webhook delivery | I (real HTTP TLS receiver, real PostgreSQL, JetStream) | `TestPartnerWebhook*` |
| 21 | Admin financial-policy authoring | P | `TestAdminFinancialPolicyAuthoringAcrossServices` |
| 22 | Payment policy enforcement | P | same (locked quote refused under superseded/revoked policy) |
| 23 | Assisted migration | I | `TestMigration*` |
| 24 | Tax/currency/FX consistency | U + I | `fx_test.go`, `TestDisplay*` |
| 25 | Business closure | I | `TestBusinessChangesApplyRepresentativeRecordContinuityAndClosureFinancialHolds`, closure Annex D test |
| 26 | Privacy, risk, legal hold | I | risk/privacy suites; `TestBusinessCRMGuestMergeApprovalConsentLegalHoldAndReversal` |
| 27 | Broker outage and recovery | P | flow 8; owner families test |
| 28 | Duplicate and out-of-order events | P | flow 8; owner families test |
| 29 | Cross-tenant rejection | P | `TestCrossServiceTenantIsolationAndConcurrentInventory` |
| 30 | Service restart and recovery | P | flow 8; Admin activation with Payment API restart |
| 31 | Concurrent financial and inventory operations | P | concurrent last-unit holds; concurrent Admin activators |
| 32 | Full regression | P + I | all five workflows on the final SHA |

Items 9–12, 23–26 are Business-internal lifecycles whose external parties are Payment readbacks or references; they are certified at integration level on real PostgreSQL. They are not claimed as process-level.

## 5. CF Meet

The Messaging v1.16.0 client is configuration-gated and fails closed; contexts carry opaque references and stay `PENDING_AUTHORITY` without Platform Access credentials. Only contract tests exist (`TestClientSpeaksPinnedCFMeetMessagingContract`). No live CF Meet integration is claimed.
