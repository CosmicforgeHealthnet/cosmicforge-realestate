# Property Operations core test rehearsal

The full Property Operations Go module completed successfully against disposable PostgreSQL 18.4 on Windows with Go 1.26.12. The run covered 36 test-bearing packages and 134 passing top-level tests. The output contained no failed or skipped tests. The standard fixture-only build tags and hosted race jobs have their own acceptance gates.

| Invariant | Outcome |
| --- | --- |
| Source-backed Business membership | A verified representative adopted the workspace. An active staff member could join that exact organisation after adoption. Staff remained separate from title authority and lost workspace access on suspension. |
| Verified property import | 100 simultaneous Business property adoptions resolved to one canonical property and one append-only audit event in 192.6199 ms. Expired title evidence blocked the verified origin view. |
| Concurrent isolation | 100 simultaneous signed HTTP reads split between an allowed property and a denied foreign property. Every request returned its expected status. The requests completed in 102.8542 ms. |
| Origin identity | Current MFA, source issuer distinction, quarantine, explicit linking, refresh rotation, replay denial and original-session revocation passed. |
| Migrations and preserved contracts | The canonical migration chain round-tripped on an empty database. Populated authority blocked rollback. The original Owner contract and Postman tests passed from the ported package. |

The initial full run found three Owner contract tests still using paths relative to their previous module location. The fixture paths were corrected and the entire module was rerun. The passing log captured at 2026-12-20T04:43:51Z has SHA-256 `b5659a461bb826205b2097bdc11b5616cb100f8563f12f52927ed670a9de32a0`. It reflects the local candidate worktree before final staging certification.

A subsequent run passed the signed `TestCanonicalMaintenanceOriginFixture` and all five `TestPropertyMaintenanceReadScope` subtests in 0.627 seconds for the package. Six focused authority integrations passed in 17.491 seconds. The 100-request samples took 116.6452 ms for isolated reads and 192.9207 ms for property adoption. The latter again committed one canonical property and one audit event. The signed fixture also denied a mismatched Verification authority and ambiguous or reassigned origin aliases. [Canonical API handoff](candidate-api-handoff.md)

## Latest full module rerun

The later full `go test -count=1 -timeout=18m -json ./...` run completed against the disposable PostgreSQL cluster with 174 top-level tests passing across 39 test-bearing packages. No test skips or failures were recorded. This run includes the 38 retained Owner and Business tests and the scoped Verification readback fix. Its raw JSONL capture has SHA-256 `75dee3993c7a1dac952ffc703f6c6acbb8724005112d2d0bae9551631933d28d`. Tagged fixtures and hosted race-instrumented process jobs have separate records.

## Linked workspace session and role refresh

Six focused PostgreSQL integrations passed in 15.635 seconds. The 100-request property adoption sample took 205.4367 ms and produced one canonical property and one audit event.

`TestOriginSessionsRequireVerifiedProofAndPreserveWorkspaceSeparation` used signed token exchange and the real import store. One canonical account could list and select distinct Owner and Business workspaces after explicit linking. An Owner-only session could not select the company. An unscoped or revoked Business proof removed company access while the linked Owner session remained active. A fresh scoped Business proof restored access. `TestVerifiedBusinessWorkspaceKeepsStaffAndPropertyAuthoritySeparate` moved the representative role to a different source account. Both canonical roles and versions updated once, with two audit events. A revoked membership stayed revoked, and the denied reimport preserved the prior legal-party expiry.

The final run of both focused cases completed in 12.161 seconds. The raw local log SHA-256 is `afdfc17dc2ced6324864170b15931cbe07bc7c294d823a125087a31d2f126c54`. This run seeded synthetic source identity and KYB decisions.

## Verified property authority renewal

Six focused PostgreSQL integrations passed together in 15.483 seconds. The Business case verified a new representative could re-adopt the same canonical property after the old representative lost authority. Re-reading the same Verification case respected the earlier expiry. The Owner case verified renewal from a later current title case after the old one expired. A reassigned alias, mismatched stored evidence, restricted property or explicitly revoked grant rejected re-adoption without writing a refresh audit record.

A targeted rerun added independent-grant coverage and passed in 7.59 seconds. The import left both the active independently authorized grant and the expired independent grant intact. The same test sent 100 concurrent adoptions and again found one canonical ID and one adoption audit event.

The full module then passed 177 top-level tests across 39 test-bearing packages, with zero failures or skips. This run covered the refreshed property grant rules, signed Business company evidence delegation, and the Owner verification transaction fix. The raw JSONL SHA-256 is `a38fb44f8e85eb8fc56272fa4f230e5d8042772b873c9b1c462ac93025c8557e`. The run preceded re-porting the additional original Owner title consent and shortlet cases, which have separate records.

## Original Owner ownership and shortlet checks

Five retained tests from the pinned Owner source passed against the consolidated schema in 9.830 seconds. `TestCoOwnersConsentAndGuardedTransfer` preserved invitation and consent scope, refused an unauthorized representative capability and a transfer without consent, and checked a scoped verified transfer's readback. The four shortlet cases checked the original property clock and access window, concurrent availability, stay and damage, protected platform payment/refund and hold expiry, and external calendar sync using local Payment and calendar doubles. The pinned source verifier retained its 19 Provider mappings, 233 source files and 41 migrations. The focused run had zero skips. Raw SHA-256 `2bc0ef3d6a88d735342b0fcb69ea4d2b4e297a70b0a309d2a9f0b8324bf72194`.

Four additional exact Owner tests passed in 8.295 seconds on disposable PostgreSQL. `TestInquiriesAndViewings` checked lead and viewing permissions. `TestPropertyLifecycleOwnershipVerificationAndEvents` checked property history and authority transitions. `TestResidentialLeaseLifecycle` checked the lease, deposit and protected releases. `TestUtilitiesAndServiceCharges` checked utility records, evidence and meter readings. The source verifier passed with the original 19 Provider mappings, 233 source files and 41 migrations. All four passed with zero skips. The isolated package harness used test doubles for Payment, Media and Verification. Raw SHA-256 `14cfe928087e77cb975f788edd236d21204ea09322ca9b90ca6a49085bbc2181`.

## Personal shortlet quoted-price boundary

The retained Owner booking command checks the expected pricing version, currency and upfront amount inside the reservation transaction. A mismatch returns `STAY_PRICE_CHANGED` before storing a reservation, guests, audit records, outbox records or calendar effects. Replay through an original source reference must match the accepted price. Historical callers can omit the expected price. The candidate input contract is generated from the retained schema and checked against the unchanged legacy fields.

Ten focused Owner contract, generated schema and PostgreSQL shortlet checks passed with zero skips. They included `TestShortletExpectedPriceBeforeReservation` and the four original retained shortlet cases. The raw JSONL SHA-256 is `0f855f74e0bc612587a23ee5b84609c2bc90eb3c7c6d6a10dc37bc0036b22aac`. The [candidate contract](../../../contracts/schemas/property-operations-personal-booking.schema.json) SHA-256 is `69da6a14ea43a03fbe578f14369c0f0127ecc98bb0b2a243926d25dea53b2f46`.

## Original Business revenue management checks

Three exact pinned Business RMS tests passed on disposable PostgreSQL 18 in 19.321 seconds. `TestBusinessRMSOverrideRejectionIsolationAndSimulationReplay` verified replay and restricted rate overrides. `TestBusinessRMSGovernedApplicationSimulationAndCompensatingRollback` applied an approved recommendation once under concurrent attempts and preserved a separate compensating rate revision. `TestBusinessJourneyRMSUnknownChannelOutcomeNeverSucceeds` preserved the queued unknown channel result and its reconciliation finding. The package tests used an isolated clock and signed channel simulator. The original source verifier retained its 15 Business and 19 Owner Provider mappings. Raw log SHA-256 `abc075896073824b326647bbfe36bacbc1da79a34a11d451102d903345f0eb93`.

## Qualified property identities and current representative checks

Four focused PostgreSQL integrations ran in 15.713 seconds without skips. The company adoption fixture started with an existing Owner property with the same original UUID. One hundred concurrent company requests created one distinct Business property and one audit event in 295.7429 ms. The same run exercised title renewal, current representative membership, stale title and revoked membership denial, separation of linked Owner and Business sessions, and a rollback guard for populated authority. Raw log SHA-256 `0f059ee03e69da548820fa96f2e9bf108bf5290a423de6560a76ec8f87dd8423`.

The tagged Business graph fixture passed on a new fully migrated sandbox. Signed reads preserved the legacy inventory hierarchy and portfolio IDs and returned only the allowed origin graph. Invalid identifiers, unrelated authority and denied scope returned errors. Raw log SHA-256 `dffe8e0a4dcd566845a0cc6880a51a8c8be3568a793155d84a908b54b01c277d`.

The paid-supply migration rehearsal imported 415 rows and reconciled all 595 origin tables. The same source UUID and property name produced two qualified references. The contested personal ownership claim and its co-owner kept their original records, and the contested claim conferred no property authority. Both source replays copied zero rows. The restored target retained the original paid supply order, protected allocation and exact journal receipts. Raw log SHA-256 `9aa1499c9232b450a13a4eed78ba28f1345fb42cbd7162e22d88bc58e2440c5a`.

### Existing Verification and company representative handover

A real consolidated process verified a proposed successor through the existing Verification Service and an exact company approval. The company used its existing authorization chain. A mismatched verification or missing independent approval failed before the role changed. The accepted action changed the exact representative once and denied a replay outside the original version. Raw process log SHA-256 `0769bdf42f79e34a6d722855fffb48842f042ae9a0aa238792688c39b6f01701`. The retained Business integration and Verification's signed evidence tests separately passed. Raw SHA-256 `919f8008d201243b08e020a541d52ee468790cae97977607fa8baf044711e2e6` and `de4bae95e36ebe4765f56d5c91c4a14972e771aaa421bd9bcbf09589124c5918`.

The paid-supply reconciliation was rerun through canonical migration 7. The restored 415 rows retained the paid order history, protected allocation, distinct qualified property references and disputed co-owner evidence. Raw SHA-256 `e9716d324f96a737dccdfa24b4863d00cd63eea778fb3d5f0e74d96b98f21ff4`. The full local Property Operations run passed 213 top-level tests across 40 test-bearing packages and identified one route inventory expectation that still reflected the previous count. The updated four-test dispatch suite passed with 1,463 public bindings, 155 signed bindings and 67 exclusions. Full-run SHA-256 `6b234d2a2fd16ced7b9892212ec13ce0b153c0f0dda8d0bdf1379bcdfa8ce623`, dispatch rerun SHA-256 `eda9784a0747594aad8755debe1f62b0703d6f990ac76a6829da75b8b9e1a68a`.
