# Property Manager staging readiness

What the staging deployment of the Property Manager backend needs. This branch changes no deployment configuration; everything below is for the deployment owner to apply. Production promotion, VPS changes and external provider activation are out of scope here.

The all-service VPS deployment (Compose gaps, databases, secrets, order of execution, rollback) is planned in `docs/deployment/staging-vps-deployment-plan.md`. Nothing has been deployed yet.

## Services and databases

| Service | Database | Migrations added for PM |
|---|---|---|
| property-manager-service (API + worker) | `property_manager_db` (owned alone) | 00001-00024 |
| individual-owner-service | owner database | manager delegation, receivers, field records, approval withdrawal (through 00030) |
| business-operations-service | `business_operations_db` | manager appointments, fees, receivers, viewings, approval withdrawal (through 00047) |
| admin-service | admin database | 00005 (PRIVACY_REQUEST cases) |
| notification-service | notification database | 00005, 00006, 00008 (manager templates) |
| marketplace-service | marketplace database | 00006 (manager directory) |
| verification-service | verification database | 00004 (financial attestations) |
| artisan-service, professional-services-service | their databases | 00004 (directories) |

Every service runs `migrate up` before its API and worker start (the e2e platform does the same).

## Environment variables

property-manager-service (API and worker):

| Variable | Purpose | Without it |
|---|---|---|
| `DATABASE_URL` | `property_manager_db` | does not start |
| `NOTIFICATION_SERVICE_URL` | sign-in codes, invitations, reminders | passwordless sign-in cannot deliver codes |
| `VERIFICATION_SERVICE_URL` | identity and firm KYB decisions, beneficiary attestation | verification unavailable; nothing publishes |
| `MEDIA_SERVICE_URL` | evidence checks, report and privacy-export PDFs | evidence refused; documents stay pending |
| `INDIVIDUAL_OWNER_SERVICE_URL` | owner source commands, reads, quotes | owner mandates cannot act |
| `BUSINESS_OPERATIONS_SERVICE_URL` | Business source commands and reads | Business mandates cannot act |
| `PAYMENT_SERVICE_URL`, `PAYMENT_LEGAL_ENTITY` | fee readback, earnings wallet, payouts | obligations stay DUE |
| `ADMIN_SERVICE_URL` | complaints, fee disputes, payouts, privacy cases | cases stay pending in PM |
| `ARTISAN_SERVICE_URL`, `PROFESSIONAL_SERVICES_SERVICE_URL` | provider directory and matching | provider search unavailable |
| `PM_INVITATION_ACCEPT_URL` | link in staff invitation emails | staff invitations refused (503 FEATURE_UNAVAILABLE) |
| `PM_SWEEP_INTERVAL` | worker sweep period | default applies |
| `OUTBOX_POLL_INTERVAL` | outbox relay period | default applies |

Other services:

| Service | Variable |
|---|---|
| business-operations-service | `PROPERTY_MANAGER_SERVICE_URL` |
| individual-owner-service | `PROPERTY_MANAGER_SERVICE_URL` |
| admin-service | `PROPERTY_MANAGER_SERVICE_URL` |
| marketplace-service | `PROPERTY_MANAGER_SERVICE_URL` (manager directory projection reads) |
| verification-service | `PAYMENT_SERVICE_URL` (beneficiary attestation) |
| artisan-service | `VERIFICATION_SERVICE_URL` |

The gateway routes `/api/v1/property-manager` to property-manager-service and trusts its JWKS; internal routes are not exposed (`TestPMGatewayForgedTokensAndMassAssignmentRealProcess`).

## Data that must exist

- An Admin-authored, approved `MANAGER_FEE` financial policy at payment-service (maker-checker with MFA) whose evidence services include individual-owner-service and business-operations-service. Without it no fee can be paid.
- Notification templates (seeded by notification-service migrations): `manager.mandate_updated`, `manager.handover_opened`, `manager.report_due`, `manager.privacy_request_updated` and the sign-in and invitation templates.

## Pending external activation

| Item | State |
|---|---|
| CF Meet (video inspections, meeting participants) | provider activation pending (S16-01); revocation of meeting participants follows activation |
| Physical access devices (smart locks) | PM stores references only; device activation pending |
| Live payment provider | staging uses the provider double; live keys and settlement attestation pending |

## Operating notes

- Worker sweeps run under a Postgres advisory-lock lease: one replica sweeps at a time.
- Retention purges only operational data (expired idempotency records, sign-in codes 30 days after expiry, deduplication marks after 90 days, settled notification variables after 90 days).
- Observability: OpenTelemetry gauges `pm_operational_observation` (queues, unknown outcomes, pending readbacks); bounded and free of personal data.
- Load (single process, real PostgreSQL): see `property-manager-load-results.md`.
