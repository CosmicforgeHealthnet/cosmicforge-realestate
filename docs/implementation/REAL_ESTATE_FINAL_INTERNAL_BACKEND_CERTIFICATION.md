# CosmicForge Real Estate — final internal backend certification

**Verdict: `BACKEND_ENGINEERING_COMPLETE — EXTERNAL_ACTIVATION_AND_DEPLOYMENT_PENDING`**

This is a repository-level verdict. The Annex J staging-deployment criterion (live
migration, readiness, E2E and rollback proof on staging before any `main` promotion)
is **LIVE_DEPLOYMENT_PENDING**. Production readiness is not claimed.

Companion reports:
* `real-estate-final-specification-closure-matrix.md` — every Section 1–27, BO-1–BO-18, D.1–D.42 and Annex E–J requirement.
* `real-estate-final-cross-service-certification.md` — integration matrix, defects fixed, real-process E2E inventory.
* Workstream reports: `business-operations-partner-webhook-delivery.md`, `admin-payment-financial-policy-certification.md`, `business-operations-migration-and-currency-closure.md`, `../product/individual-owner/EVENT_COMPATIBILITY.md`.

## A. Repository identity

* Branch: `staging` only. `main`, frontend, deployments and the VPS were not touched.
* Start SHA: `38f03ac`.
* Code certified at `05187a2` (all five workflows green; see section E). Commits after it change documentation only; their own CI runs are listed in the delivery report.
* Commits in this pass: `1bfe76a` isolation/concurrency E2E · `c555d4c` Admin financial-policy authoring · `29a4679` Owner families 4–7 · `b02697a` Owner payment stream binding fix · `2360677` D.25/D.37 · `ee9b9c1` D.37 fiscal event · `1d8c86d` E2E timeout · `9c27856` D.36 outbound webhooks · `018866b` lease test civil date · `05187a2` inventory paths + module test budget (plus merge commits `e0e86a0`, `7b775ee`, `52622e8`, `9e5be2f`).
* Changed services: business-operations, individual-owner, property-manager, artisan, professional-services, marketplace, admin, payment; `shared/go/domainkit`; `tests/e2e`; contracts, Postman, CI workflow.

## B. Known blocker closure

| Blocker | What changed | Persistence | Tests | Verdict |
|---|---|---|---|---|
| Individual Owner families 4–7 | Owner-facing producer workflows and events in PM (owner mandates: accept/decline/activity), AR (owner work: quotes, job events), PS (owner engagements: quote/decline/start/report), MP (owner-listing projection, customer reports); `domainkit.ConsumeFrom`/`UpstreamHandler`; stream fixes (manager subjects, `professional` stream, owner-appointment rename to `owner.professional_appointment.updated.v1`, owner payment consumer on `finance`) | PM/AR/PS `00003`, MP `00005` | per-producer integration + real-JetStream tests; owner `TestUpstreamFixturesMatchProducerSchemas`, `TestOwnerStreamDisjointFromProducerStreams`, `TestConsumersBindToProducerOwnedStreams`; P `TestOwnerConsumedFamiliesLiveAcrossRealProducers` | PASS_VERIFIED |
| Partner webhook delivery (D.36) | registry + field allow-lists, challenge ownership verification, JetStream fan-out from committed outbox rows, lease/fencing dispatcher, HMAC signatures with rotation, SSRF-safe client, health/delivery/replay APIs, `integration.health.changed.v1` | BO `00040` | 4 `TestPartnerWebhook*` integration tests with real TLS receivers; `TestPartnerWebhookRuntimeGrantsKeepEvidenceImmutable` | PASS_VERIFIED / EXTERNAL_ACTIVATION_PENDING (real partners, secret manager) |
| Admin financial-policy authoring | drafts → preview → submit → independent MFA approval bound to version → activation with Payment readback → supersession/revocation; pending-readback sweep; Payment `supersedes_policy_id` + deactivation readback; E2E seeding replaced | AD `00003`; PAY additive change, no migration edit | AD `TestFinancialPolicyAuthoringMakerCheckerActivationAndRevocation`; PAY `TestPolicySupersessionIsAtomicIdempotentAndReadable`; P `TestAdminFinancialPolicyAuthoringAcrossServices`; `TestCrossServiceCertificationFlows` uses the authored policy | PASS_VERIFIED |
| D.25 migration/continuity | guest history (minimised), past stays, active/future reservations via canonical fenced path, informational financial-history and obligation references, dry-run, dedupe, checkpointed resume, reconciliation, audited rollback; representative change applied; identity history incl. M&A continuity; closure/fiscal-close blockers | BO `00041` | `TestMigration*` (3), `TestBusinessChangesApplyRepresentativeRecordContinuityAndClosureFinancialHolds` | PASS_VERIFIED / EXTERNAL_ACTIVATION_PENDING (legacy connectors) |
| D.37 tax/currency/FX | policy-permitted display currencies with exact half-even conversion from active source-backed DISPLAY rates, provenance, immutable reservation snapshots, `CURRENCY_MISMATCH`, `FX_RATE_UNAVAILABLE`/fallback, fiscal currency report, `fiscal.policy.updated.v1` for tax/currency/FX | BO `00041` | `fx_test.go`, `TestDisplayCurrencyPolicyFXSnapshotStalenessMismatchAndFiscalReport`, `TestDisplayConversionAppliesAfterTransactionCurrencyTax` | PASS_VERIFIED / EXTERNAL_ACTIVATION_PENDING (live FX provider, tax-law content) |

## C. Entire specification

Full row-by-row status is in the closure matrix. Summary: Sections 1–27, BO-1–BO-18, D.1–D.42 and Annexes E–J have no `INTERNAL_BLOCKER_REMAINS` row. Equivalences are D.6, D.22, D.34, D.35, D.38 (and parts of D.19, D.32, D.37), each with a named test. Additional gaps found and fixed beyond the five known blockers:

1. Owner payment consumer bound to a non-existent stream (family 3 could not start in a real deployment).
2. Owner professional consumer bound to a non-existent stream; overlapping owner/professional stream subjects; overlapping subjects inside the owner stream.
3. `fiscal.policy.updated.v1` missing for tax-profile and currency-policy versions.
4. Assisted migration did not apply representative changes; closure did not consider financial exceptions, unsettled remittances or running migrations.
5. Cross-tenant, actor-domain and concurrent last-unit inventory behaviour had no real-process certification (added).
6. CI nondeterminism (Windows path separators in the API inventory) and package timeouts exhausted by the new suites.

## D. Engineering inventory (recomputed from source)

| Service | Migrations (head) | `CREATE TABLE` | Public ops | Internal ops | Event schemas |
|---|---|---|---|---|---|
| business-operations | 41 (00041) | 411 (catalogue: 411 implemented, 21 equivalences, 0 gaps) | 1024 method/path pairs (incl. internal, webhook, partner) = OpenAPI = Postman | included | 194 |
| individual-owner | 23 (00023) | 148 | 43 + 322 domain | 6 + 85 | 27 |
| payment | 7 (00007) | 60 | 28 | 90 | 34 |
| marketplace | 5 (00005) | 16 | 16 | 6 | 4 |
| property-manager | 3 (00003) | 11 | 16 | 2 | 5 |
| artisan | 3 (00003) | 14 | 19 | 2 | 5 |
| professional-services | 3 (00003) | 13 | 22 | 2 | 5 |
| admin | 3 (00003) | 14 | 35 | 3 | 5 |
| verification | 2 (00002) | 11 | 2 | 12 | 7 |
| media-document | 1 (00001) | 12 | 4 | 8 | 6 |
| notification | 4 (00004) | 11 | 5 | 9 | 4 |
| api-gateway | — | — | 3 | — | — |

One database per service. Operation counts are from the published OpenAPI documents; parity with registered handlers and Postman is enforced by `TestBusinessRegisteredRoutesMatchOpenAPIAndOfficialPostman`, `generate_domain_services.py --check`, owner `apidocgen -check` and the payment route parity test.

Workers added in this pass: Business partner-webhook fan-out consumer (`business-operations-partner-webhooks-v1`) and dispatcher (`Runtime.RunWebhooks`), Business migration-job batches; Admin financial-policy readback sweep; owner-event consumers in PM, AR, PS, MP. All use leases/fencing or `processed_events` and stop gracefully.

## E. Testing and certification (code SHA `05187a2`)

| Workflow | Result | Run |
|---|---|---|
| Backend (lint ×14, sqlc, test ×13 with `-race` on real PostgreSQL/Redis/JetStream, E2E) | success — 30/30 jobs | https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/45920415677 |
| Architecture structure | success | https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/45920415763 |
| Contracts (generators `--check`, OpenAPI validation, JSON Schema metaschema, Postman) | success | https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/45920415674 |
| Security (gitleaks, govulncheck, Trivy) | success | https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/45920415712 |
| Images (distroless non-root builds, container smoke, health/readiness/version, SIGTERM) | success | https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/45920415773 |

Real-process E2E on Linux CI at `05187a2` (`go test -race`, package `ok` in 693 s, 0 skipped): `TestCrossServiceCertificationFlows` (8/8), `TestCrossServiceTenantIsolationAndConcurrentInventory` (4/4), `TestAdminFinancialPolicyAuthoringAcrossServices` (5/5), `TestOwnerConsumedFamiliesLiveAcrossRealProducers`, `TestCrossPlatformBootsEveryOwningService`, `TestFoundationPlatformEndToEnd`, `TestMarketplaceBusinessSupplyContractRealProcess`, and owner journeys `TestOwnerAccountJourneyThroughGateway`, `TestOwnerDomainJourneyThroughGateway`, `TestOwnerConsumesRealProducerEvents`, `TestOwnerFunctionalJourneyWithRealServices`, `TestOwnerRealProcessTracingAndReadinessRecovery` — all PASS.

Migrations: goose empty → head and populated-upgrade tests (`TestOutboxMigrationFromEmptyDatabase` at version 41, `TestAnnexDUpgradeFromPopulatedSchema37`) pass; sqlc diff clean.

Image digests built from `05187a2` (`ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/<service>:sha-05187a265ad69cc0683b90407ec5adc322e43dbe`):

| Image | Digest |
|---|---|
| admin-service | `sha256:7240a52e94b90496ed0c88ab5022c47bd182ac7184fc334c070555696b5f6010` |
| api-gateway | `sha256:cd600f6859a09bde21b51728f78b9699b7f868bf300360a65f5962968471f953` |
| artisan-service | `sha256:e1b59933f8e0e044154dd22d0665f25476d9591833d19c3dd8bd34707e9f17ca` |
| business-operations-service | `sha256:02be0f28a5033cb3278bedd1ca31f679995ddf8ac47c29df49f9af5ce99837a8` |
| individual-owner-service | `sha256:d4e5d81378390069577ea1712419e6df15133f75e3be26303a0aeef6f9535e58` |
| marketplace-service | `sha256:b2715f7e0f44d1ed843e3709c003bd782835419130f681ac84771a89b4b738ec` |
| media-document-service | `sha256:17bd746fd2724bac1db47f1d01234c9bcecec7b00710c1732c20762b8f923e17` |
| notification-service | `sha256:85b491027cec59319d2afc39ce87e308ae36582f1dee45fea0ebdac27b542794` |
| payment-service | `sha256:de6db11654dcc0a405260fdf48abde4d0dfe9943cb99115593aa7e309fc28ef0` |
| professional-services-service | `sha256:79c99a58ce8676fec881f2da9d5e0b9a52cdc56f2d2676ee5744fe646b125a83` |
| property-manager-service | `sha256:4a53ac566a895e7c19178b71ef48e41adf4d219d95c526db64b2dd97b331706d` |
| verification-service | `sha256:665b29509078561e42be425f62537dded272e027d38128849137ced2d267f6a3` |

These digests certify `05187a2` only; a later commit's images are certified by that commit's own Images run.

## Annex J checklist

| Criterion | Status |
|---|---|
| BO-1–BO-18 truthful closure reports and commits | PASS_VERIFIED (closure matrix) |
| `business_operations_db` reproducible from empty; sqlc current | PASS_VERIFIED |
| Route, event, Postman/OpenAPI drift tests pass | PASS_VERIFIED |
| Marketplace first-party channel working before OTAs | PASS_VERIFIED (flows 1–2) |
| Channel simulation: dedupe, fencing, recovery, quarantine | PASS_VERIFIED (I) |
| RMS apply/rollback and approvals race tests | PASS_VERIFIED (I, `-race`) |
| Hotel front desk, housekeeping, folio, cashier, night audit E2E | PASS_VERIFIED (I journeys; check-in/out also P) |
| Residential/commercial/land/development preserve boundaries | PASS_VERIFIED |
| No direct payment-provider call from Business | PASS_VERIFIED (boundary gate) |
| No raw media bytes or chat history in `business_operations_db` | PASS_VERIFIED (boundary gate; inbox test) |
| Security scans and race tests pass; no required test skipped | PASS_VERIFIED (`CF_REQUIRE_INTEGRATION=1`; 0 E2E skips) |
| Distroless/non-root image, health/readiness/version, graceful SIGTERM | PASS_VERIFIED (Images) |
| Staging deployment migration/readiness/E2E/rollback proof | LIVE_DEPLOYMENT_PENDING |

## Known limitations (not internal blockers)

* Marketplace and Business read only the Payment policy snapshot's `active` flag; a deactivated policy is still refused by Payment (no money moves), with a less specific error upstream.
* `CUSTOMER_FUNDING` policies cannot be authored from Admin because Payment does not list that family.
* Imported active reservations are priced at the current canonical rate (legacy amount retained and reconciled); in-house stays and platform-collect bookings are not importable by design.
* Availability responses carry no prices, so display conversion applies to quotes.
* Beneficial-owner and registered-address changes are recorded in identity history; the organisation record has no columns for them.
* Owner `/managers/search` is not available; owners enter the manager account id.
* New capability `integrations:replay` is granted to owners of organisations registered from now on; existing owners need a grant.
* The cross-platform E2E harness runs on Linux only (notification-service refuses its dev capture file on Windows by design).

## F. Remaining activation work (external or deployment)

* Live payment provider (Paystack keys and webhooks).
* Production KYB/property-verification providers; Verification representative assertions.
* Booking.com and Airbnb partner onboarding and certification.
* CF Meet Platform Access credential, service principal and account principals.
* Production email/SMS/WhatsApp providers.
* Partner webhook endpoints and the production secret manager mount (`WEBHOOK_SIGNING_SECRETS_DIR`).
* Live FX provider; jurisdictional tax-law policy content.
* Legacy-PMS-specific import connectors; Payment-owned ledger import.
* Smart-lock, insurance, financing, e-signature, accounting/POS and market-data providers.
* Staging deployment, live staging migrations (00040, 00041, Admin/PM/AR/PS 00003, Marketplace 00005, runtime grants, NATS permissions for the new durable consumers), off-server backup/restore drill, rollback proof.
