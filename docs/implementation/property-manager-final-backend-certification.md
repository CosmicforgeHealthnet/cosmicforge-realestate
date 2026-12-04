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

Final code SHA `6f8115a66faaf5abf1f4830d7ed7071b7c1f6432` (staging): Backend (every service test and lint job, sqlc drift check, end-to-end with all foundation components as processes), Contracts, Security, Images and Repository structure all **succeeded**. The documentation-only commit that records this certification must show the same five green runs.

Images built and pushed for `sha-6f8115a66faaf5abf1f4830d7ed7071b7c1f6432` (`ghcr.io/cosmicforgehealthnet/cosmicforge-realestate/<service>`):

| Image | Digest |
|---|---|
| admin-service | `sha256:a717255a959b2fe28d527c790c0154f36662cddcd7567d2fdf007bd1e4b7ffd2` |
| api-gateway | `sha256:cda75ee45db12a78b74435fa6a36ddaa8b45cfbc8fda30e2c4ec54135f35c2b4` |
| artisan-service | `sha256:ff33aeac52bf355d9c4a52913ac0e203f5b78bc15eed97e279420a9537e05a7c` |
| business-operations-service | `sha256:846ea4d051e4ce6fd56912cc3c7a07aa4ca2e2a888c38888f668a994f65873c3` |
| individual-owner-service | `sha256:ae63367b0e686577db3a8808121e3597875d24f2dc478dc0110b21df926afd92` |
| marketplace-service | `sha256:f8ddb952d9726819d1819537ffb0a52ceecf51ac2a55f2fdf8f1beefbac8d110` |
| media-document-service | `sha256:23056e757ec7aec103e7a9b332eaa166609443ada4eeb903b50fa70d739ffaea` |
| notification-service | `sha256:8ed8beac2bcb0fde78b87c2842f159f36047f7ef19c3944f555bda7bb8a631af` |
| payment-service | `sha256:36c098df918fa736d66618908d6cf2bf3b1c792144c74b1a3a9f3d642cbc8950` |
| professional-services-service | `sha256:d6faa3329c89db1f0c442ca9ca09011014a0e5f3fabe43aab63c79cc6fd2c782` |
| property-manager-service | `sha256:a6dcb23838fbac55473d8165696e0bc64295cf462d4984fcfc9d1e978624bf02` |
| verification-service | `sha256:969238aa15e273ac6736b48493ab528cbff1064e00516aa98e3c8d6555e84e4f` |
