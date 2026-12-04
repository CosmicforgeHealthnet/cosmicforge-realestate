# Property Manager backend certification

Branch `staging`. Backend only: no frontend, production, `main` promotion, VPS or deployment configuration changes were made. External provider activation (CF Meet, physical access devices, live payment provider) is outside this certification.

## Verdict

**PROPERTY_MANAGER_BACKEND_COMPLETE — EXTERNAL_ACTIVATION_AND_DEPLOYMENT_PENDING**

Every requirements-matrix row is DONE except four, and none of those four waits on Property Manager code:

- **S16-01 (CF Meet):** provider activation.
- **S15-04 (refund execution), J08 (rent collected on platform), J10 (artisan payment readback):** their only remaining parts are payment collection and refund execution through payment-service. These were deferred together with the live payment provider by the user's decision of 2026-12-04, and the matrix marks them DEFERRED_BY_DECISION.

Everything else in those three rows is certified, including the Business tenancy and Business maintenance journeys with real processes and percentage fees on Business verified revenue.

## Evidence

| Deliverable | Where |
|---|---|
| Requirements matrix (rendered from JSON; `--check` in CI) | `property-manager-requirements-matrix.md` |
| Spec catalogue: routes, tables, events, workers (checked against the code) | `property-manager-catalogue.md` |
| Database catalogue (generated from the migrations) | `property-manager-database-catalogue.md` |
| API, event and worker inventory (generated from the contracts and `app.go`) | `property-manager-api-event-worker-inventory.md` |
| Cross-service certification (generated from the matrix) | `property-manager-cross-service-certification.md` |
| Pricing and agreements | `property-manager-pricing-and-agreements.md` |
| Staging readiness: environment variables, data, pending activation | `property-manager-staging-readiness.md` |
| Load results (measured) | `property-manager-load-results.md` |
| State machines | `property-manager-state-machines.md` |
| Progress log (every batch, commit and new environment variable) | `property-manager-progress.md` |

## Verification

Local runs on the final code (Windows, PostgreSQL 17, one JetStream broker):

- property-manager-service: unit and integration suites pass.
- individual-owner-service, admin-service, notification-service integration suites pass (two notification capture-file unit tests are Linux-only and are skipped in effect on Windows; they pass in CI).
- business-operations-service: the manager, delegated-command, migration and contract integration tests pass; the full suite runs in CI (it exceeds 30 minutes locally).
- tests/e2e: the full suite passes, including every `TestPMJ*` journey (Business J04, J08, J10 and J15 among them), `TestCrossServiceCertificationFlows` and `TestPMGatewayForgedTokensAndMassAssignmentRealProcess`.
- Contract generators: every `--check` passes.

CI on the final code SHA: all five workflows green (see "CI" below).

## Approved decisions applied

1. Manager access revocation only where the mandate explicitly authorizes it.
2. Fees are paid inside CosmicForge by the owner or the Business organisation through payment-service, under the Admin-authored `MANAGER_FEE` policy; certified with real processes for both payers.
3. Passwordless sign-in (email plus one-time code) for managers; accounts live in `property_manager_db`.

## Deferred or external

| Row | What waits |
|---|---|
| S16-01 | CF Meet activation (external provider) |
| S15-04 | Refund execution through payment-service (financial case, refund rail, provider refund capability). An Admin refund decision holds the fee; a reversed line moves it to REVERSED |
| J08 | Rent collected on platform through payment-service in a real process (owner on-platform rent is certified in-process by payment-service `TestActualOwnerFinancialCoreConsumer`) |
| J10 | Payment readback of an on-platform artisan payment |

## CI

Code SHA `bec4966ea58494d02385630b5836267c5a962a48` (staging): Backend (every service test and lint job, sqlc drift check, end-to-end with all foundation components as processes), Contracts, Security, Images and Repository structure all **succeeded**. The following documentation-only commit (this certification) must show the same five green runs.

Images built and pushed for `sha-bec4966ea58494d02385630b5836267c5a962a48` (`ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/<service>`):

| Image | Digest |
|---|---|
| admin-service | `sha256:f6621c4b88403e83a1b8bfc7f5d28fe83f8f3e6e8c0b1b50acebc8f85f295658` |
| api-gateway | `sha256:2de9e64aa50861a179fe43f535aa4c1d85c240b223913b09a35c3d54ba939cbd` |
| artisan-service | `sha256:7c48dcff2c2a8a9cb7714f4171585d73a3522270e451e15f5a93248650b2b80d` |
| business-operations-service | `sha256:018fa1db90f41ffce8da517dc74764507af66462347d5562c38bf45fda009199` |
| individual-owner-service | `sha256:12f56d89f2b1b7848ac4a8360c58c4d7fc884e725c3b9a32a0a71bba75ad9f14` |
| marketplace-service | `sha256:6b3535ed26071aa07020174a754d6ef1fe5b4c14f1d0ce7a02e27091636b250e` |
| media-document-service | `sha256:46f167dc8876b7aa9f4d08de9e3394ac3259ec8da114610d29c9d3ec458d2583` |
| notification-service | `sha256:e28cedde669dd452f06c4e14a88e3685ac46b61fd4832f21c5ce7542a505e247` |
| payment-service | `sha256:165e6b582a125d04cd185728149248e71394db6ca5851593422dc8ae45c0f68f` |
| professional-services-service | `sha256:88d69dcf769b0129a298f5ab2b481feab5718f6e2ed917e658391d4cca8c0aea` |
| property-manager-service | `sha256:c7f33dbac5cd102247194a38f7da9e4ffd6974be81dbb3366f8d3190aa2dadc0` |
| verification-service | `sha256:c6b179b524ed179cffef4868d043d7e28d45a5324dc96724ee10b2381d9fa616` |
