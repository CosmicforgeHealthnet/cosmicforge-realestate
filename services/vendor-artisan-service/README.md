# Vendor & Artisan Service

Type: **user-domain service**  
Database authority: **artisan_db**

Build the API, worker and migration commands from `services/vendor-artisan-service`. All three commands and the catalogue job use one image digest. The [compatibility register](../../docs/architecture/VENDOR_ARTISAN_COMPATIBILITY.md) records why the runtime keeps its original issuer, producer, service audience and actor domain.

The public API uses `/api/v1/vendor-artisan`. The `/api/v1/artisan` routes use the same handlers, accounts and idempotency records. The existing `artisan-service` service identity and `artisan` domain continue to identify the runtime during migration.

## Email access and onboarding

Configure `NOTIFICATION_SERVICE_URL` and `VENDOR_ARTISAN_OTP_KEY_FILE` on the API and worker to enable email access. The key file contains the same unpadded base64url-encoded secret on both processes. Generate at least 32 random bytes. The worker submits codes to Notification, which owns channel delivery. Enable the gateway session assertion before updating the service API, so user session checks receive the signed session ID.

Email verification creates an identity with no Vendor or Artisan role grants. The onboarding API saves independent role applications on a legal workspace draft. Legacy Artisan accounts can continue using their existing work routes.

Use `POST /api/v1/vendor-artisan/workspaces` to create a separate Business workspace under the same sign-in. Use `POST /api/v1/vendor-artisan/roles/applications` to start the other role on a submitted workspace. Each workspace has separate legal verification. Submitting a new role preserves existing applications.

After submitting a category application, upload its evidence with `purpose=CATEGORY_ELIGIBILITY`, the role and the category key. Category case creation uses the same workspace, role and category. Verification owns the independent evidence decision, which does not grant role or publishing permissions.

There are no passwords. `POST /auth/register` takes an email address and a phone number, `POST /auth/login` takes either one, and both answer with a one-time code that `POST /auth/otp/verify` exchanges for a session. Accounts from before migration 210 keep their ID, roles, sessions and history and sign in with a code to their email address; their password hashes are deleted. A phone number signs in once `POST /auth/contact` has confirmed it.

Set `ARTISAN_LEGACY_SELF_REGISTRATION=false` so that new accounts hold no provider role until they are approved. When it is unset, new accounts still receive the older Artisan role.

## Legacy identity check

Use `migrate legacy --verify` after migration 106 and after restore. The read-only check reports aggregate counts and a SHA-256 digest. Match them to the protected [migration record](../../docs/implementation/vendor-artisan/migration-and-rollback.md). Review status preserves account access without assigning a legal entity or granting Vendor permissions.

## Catalogue seed

After upgrading the Provider database, run `migrate catalogue --dry-run` to review the pinned source version, digest, and insert count. Run `migrate catalogue --apply` against the intended Provider database to import the draft. The importer refuses changes to a recorded seed checksum and refuses collisions with different existing data. The seed contains no publication approvals.

Reapplication checks the exact prior verification and latest attempt. A replacement needs step-up and fresh proof. For itemized legal submissions, pass parallel `evidence_types` and `media_ids` arrays. Read `/onboarding/options` for the legal entity's required and optional types. A combined legacy dossier can omit the type list. Addresses, tax, ownership, signatory and bank documents stay in restricted Media. Payment retains control of beneficiary and account verification. Role preferences and availability never authorize a listing or reserve a worker.

The owner may create named staff permission bundles through `/workspaces/{id}/staff-roles` and invite by `template_id`. Each invitation copies the exact permissions and warehouse. A retired template cannot be used for new acceptance. Revoke active memberships separately to preserve a deliberate handover. The register owner can reconcile an open drawer after a cashier departs.

For a pristine, unused seed only, `migrate catalogue --rollback-draft <sha256>` requires the full embedded digest and a database connection. Run inspection first. A changed label, relation, schema, policy or unit set stops the operation. Any recorded publication policy, listing, role application or other import blocks deletion. Foreign keys remain enabled. The command operates on the configured Provider database. Once a release has dependent records, use the [staging recovery procedure](../../docs/implementation/vendor-artisan-staging.md).

## Inventory, prices and commitments

Use the [warehouse guide](../../docs/implementation/vendor-artisan/inventory-and-warehouses.md) for stock ownership, independent counts and receiving discrepancies. Read the stored product schema using GET /vendor/products/{id}/schema. Appending variants requires the expected version and a new SKU per variant. The total limit is 100. Prior versions and SKU identities remain intact.

The [pricing guide](../../docs/implementation/vendor-artisan/financial-policies.md) covers validity, order quantities, scope selection and checkout commitments. A register stock search takes either sku or gtin and returns the local tiers. The sale command checks the exact lot, selling period and price again. Keep buyer-specific order references private.

Refer to the [operation index](../../docs/implementation/vendor-artisan/api-event-worker-inventory.md), [schema catalogue](../../docs/implementation/vendor-artisan/database-catalogue.md), [cross-service checks](../../docs/implementation/vendor-artisan/cross-service-certification.md) and [staging review](../../docs/implementation/vendor-artisan/staging-readiness.md).

## Public profiles and challenges

Review [directory access and appeals](../../docs/implementation/vendor-artisan/security-and-privacy.md). Dedicated upload purposes separate moderated profile images from job photographs, certificates and identity evidence. Price, skill, capacity and rating filters apply before pagination. A role challenge is bound to the exact rejected decision and never activates a grant on its own.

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

## Domain rules and catalogue indexes

The HTTP handlers and transaction coordination remain in `internal/usecases`. They call the registration and evidence checks in `internal/shared`, typed field validators in `internal/taxonomy/schemas`, volume pricing in `internal/vendor`, calendar and emergency dispatch policies in `internal/artisan`, and the fulfilment and legal-party checks in `internal/combined`. All packages share one Provider database and migration chain.

[The seed manifest](catalogue/seed-manifest.json) pins the embedded source and generated review indexes. The [Vendor](catalogue/vendor/departments.json) and [Artisan](catalogue/artisan/departments.json) indexes distinguish cross-links from canonical types. [Schema groups](catalogue/schemas/index.json) associate type IDs with the template, schema version and a digest of the ordered attribute definitions. [Unit codes](catalogue/units/codes.json) come from the same seed. The indexes confer no publication rights.

Run `python scripts/contracts/render_provider_inventory.py --check` from the repository root to verify the indexes and manifest. Run the same command without `--check` to regenerate them after a reviewed seed revision. Only the original checksummed taxonomy is imported.
