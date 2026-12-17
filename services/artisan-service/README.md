# Vendor & Artisan Service

Type: **user-domain service**  
Database authority: **artisan_db**

The public API uses `/api/v1/vendor-artisan`. The `/api/v1/artisan` routes use the same handlers, accounts and idempotency records. The existing `artisan-service` service identity and `artisan` domain continue to identify the runtime during migration.

## Email access and onboarding

Configure `NOTIFICATION_SERVICE_URL` and `VENDOR_ARTISAN_OTP_KEY_FILE` on the API and worker to enable email access. The key file contains the same unpadded base64url-encoded secret on both processes. Generate at least 32 random bytes. The worker submits codes to Notification, which owns channel delivery. Enable the gateway session assertion before updating the service API, so user session checks receive the signed session ID.

Email verification creates an identity with no Vendor or Artisan role grants. The onboarding API saves independent role applications on a legal workspace draft. Legacy Artisan accounts can continue using their existing work routes and credentials.

Use `POST /api/v1/vendor-artisan/workspaces` to create a separate Business workspace under the same sign-in. Use `POST /api/v1/vendor-artisan/roles/applications` to start the other role on a submitted workspace. Each workspace has separate legal verification. Submitting a new role preserves existing applications.

After submitting a category application, upload its evidence with `purpose=CATEGORY_ELIGIBILITY`, the role and the category key. Category case creation uses the same workspace, role and category. Verification owns the independent evidence decision, which does not grant role or publishing permissions.

At cutover, set `ARTISAN_LEGACY_SELF_REGISTRATION=false` so new accounts enter through email verification. The setting preserves legacy password sign-in and refresh for existing accounts. Existing environments default to the legacy registration behavior until the setting is applied.

## Catalogue seed

After upgrading the Provider database, run `migrate catalogue --dry-run` to review the pinned source version, digest, and insert count. Run `migrate catalogue --apply` against the intended Provider database to import the draft. The importer refuses changes to a recorded seed checksum and refuses collisions with different existing data. The seed contains no publication approvals.

## Account and authentication ownership

This service owns the accounts used by its product/domain, including the domain's user records, credentials, sessions, devices, roles and permissions. There is no central Real Estate identity microservice.

Reusable cryptographic/auth/session primitives live under `shared/go/`, but persistence and account authority stay inside this service and `artisan_db`.

## Non-negotiable boundaries

- This service is the only application service allowed to read/write `artisan_db`.
- It must never query another service's database.
- Immediate cross-service needs use authenticated `/internal/v1/*` APIs.
- Durable asynchronous propagation uses versioned events over NATS JetStream with an outbox where state and event publication must be atomic.
- Public/client routes and internal service routes remain separate.
- Service-to-service calls carry calling service identity, request ID, trace ID, and actor/domain context where applicable.
- Deployment packaging uses Docker; Docker is not required for local development.
