# property-manager-service

Type: **user-domain service**  
Database authority: **property_manager_db**

Property Manager.

## Account and authentication ownership

This service owns the accounts used by its product/domain, including the domain's user records, credentials, sessions, devices, roles and permissions. There is no central Real Estate identity microservice.

Reusable cryptographic/auth/session primitives live under `shared/go/`, but persistence and account authority stay inside this service and `property_manager_db`.

## Non-negotiable boundaries

- This service is the only application service allowed to read/write `property_manager_db`.
- It must never query another service's database.
- Immediate cross-service needs use authenticated `/internal/v1/*` APIs.
- Durable asynchronous propagation uses versioned events over NATS JetStream with an outbox where state and event publication must be atomic.
- Public/client routes and internal service routes remain separate.
- Service-to-service calls carry calling service identity, request ID, trace ID, and actor/domain context where applicable.
- Deployment packaging uses Docker; Docker is not required for local development.

## Sign-in (passwordless)

Property managers register with an email address and a phone number and sign in
with a one-time code to either; there are no passwords (spec Amendment A1).

| Step | Route |
|---|---|
| Register (INDEPENDENT_MANAGER or COMPANY_REPRESENTATIVE; STAFF only via firm invitation) | `POST /auth/register` → 202 `challenge_id` |
| Request a sign-in code (`email`, or a confirmed `phone`) | `POST /auth/otp/request` → 202 `challenge_id` |
| Exchange the code for tokens | `POST /auth/otp/verify` |
| Step-up before sensitive actions (valid 10 minutes) | `POST /auth/step-up/challenge`, `/auth/step-up/verify` |
| Confirm or change the phone number, change the email address (after a step-up) | `POST /auth/phone-change/request`, `/confirm`; `POST /auth/email-change/request`, `/confirm` |
| Sessions and devices | `GET/DELETE /sessions`, `GET/DELETE /devices`, `/auth/logout`, `/auth/logout-all`, `/auth/refresh` |

- Responses to register and code requests are identical whether or not the address has an account; codes are sent in the background.
- Codes: 6 digits, stored as an HMAC keyed from the user-token signing key, single use, 10-minute expiry, 5 attempts, 60 s resend cooldown, 5 per 15 minutes per account, unauthenticated requests rate-limited per IP.
- Codes are delivered by notification-service (`NOTIFICATION_SERVICE_URL`, template `account.verification_code`, EMAIL or SMS). Without it, sign-in answers `503 FEATURE_UNAVAILABLE`; a failed delivery stays `PENDING_CHANNEL` and the worker sweep retries with a fresh code. No tokens are issued without a delivered code.
- Actor routes require this service's own access token (forwarded by the gateway), re-verified against the live session and device on every request, so logout and revocation take effect immediately.

## Code layout

| Package | Responsibility |
|---|---|
| `internal/app` | Composes the modules for the shared `domainkit` runtime; mounts every route; runs the worker sweeps |
| `internal/api` | Route registry (`Route`, `Audience`, `Mount`), JSON Schema from request types, event catalogue types |
| `internal/identity`, `internal/auth` | Manager accounts, passwordless sign-in, step-up, sessions and devices |
| `internal/verification` | Identity and firm KYB decisions through verification-service |
| `internal/trust` | Verified relationship ratings, complaints decided at admin-service, one appeal |
| `internal/firms` | Management firms, staff invitations and member replacement |
| `internal/catalogue` | Public profile and service packages, publication and directory search |
| `internal/pricing` | Deterministic management-fee engine (quotes, volume pricing) |
| `internal/appointments` | Priced in-app appointments, agreements and amendments |
| `internal/delegation` | Business and Individual Owner mandate projections, acceptance, scope and revocation |
| `internal/commands` | Typed delegated commands sent to the source service; approval requests and withdrawal; manager reads of source records |
| `internal/fieldwork` | Inspections and field tasks with Media-checked evidence, offline sync |
| `internal/providers` | Artisan and professional discovery, explained matching, quote comparison |
| `internal/reports` | Scheduled and ad-hoc reports, source KPIs, Media-rendered PDFs, performance metrics |
| `internal/fees` | Fee obligations, collection through the source app, payment-service readback, earnings and payouts |
| `internal/communication`, `internal/notify` | Communication contexts (CF Meet pending activation) and notification-service delivery |
| `internal/admincases` | Cases raised at admin-service (complaints, fee disputes, privacy) and their enforced outcomes |
| `internal/workspace` | Termination handover, key custody references, insurance incidents, preferences, consents, privacy requests and account closure |
| `internal/documents` | Shared PDF rendering and Media upload/download for reports and privacy exports |
| `internal/workers` | Report reminders, retention and other sweeps under an advisory-lock lease |
| `internal/events`, `internal/outbox` | Event catalogue and the transactional outbox relay to NATS |
| `internal/integrations` | Signed clients for CF Meet, Media, notification, payment and verification |
| `internal/observability` | Bounded operational gauges (`pm_operational_observation`) |
| `internal/apidoc`, `cmd/apidocgen` | Generate the public/internal OpenAPI, event schemas and the `04 Property Manager` Postman folder from the registry |

Binaries: `cmd/api`, `cmd/worker`, `cmd/migrate` (migrations in `migrations/`, currently 00001–00024).

Each module declares its routes (handler and documentation together) and the
events it produces. After changing a route or event, run from this directory:

    go run ./cmd/apidocgen

`internal/apidoc` tests fail when committed contracts drift from the registry,
when a route lacks a handler, or when the code emits an uncatalogued event.

## Documentation

| Document | Contents |
|---|---|
| `docs/specifications/CosmicForge_Property_Manager_Full_Backend_Implementation_Spec_v1.0.md` | The specification |
| `docs/implementation/property-manager-final-backend-certification.md` | Final status, CI evidence, image digests |
| `docs/implementation/property-manager-requirements-matrix.md` | Every requirement and journey with its status and evidence |
| `docs/implementation/property-manager-progress.md` | Progress log, how to run tests and regenerate contracts |
| `docs/implementation/property-manager-api-event-worker-inventory.md` | Routes, events and workers (generated) |
| `docs/implementation/property-manager-database-catalogue.md` | Tables and ownership (generated) |
| `docs/implementation/property-manager-catalogue.md` | Spec route catalogue coverage (generated) |
| `docs/implementation/property-manager-cross-service-certification.md` | Cross-service flows and their tests (generated) |
| `docs/implementation/property-manager-state-machines.md` | State machines |
| `docs/implementation/property-manager-pricing-and-agreements.md` | Pricing, agreements and fee collection |
| `docs/implementation/property-manager-load-results.md` | Measured load results |
| `docs/implementation/property-manager-staging-readiness.md` | Environment variables, data and activations for staging |
| `docs/deployment/staging-vps-deployment-plan.md` | All-service VPS deployment plan (not yet executed) |
