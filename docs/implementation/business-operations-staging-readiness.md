# Business Operations staging readiness

> **Superseded (2026-11-27):** current status is in `REAL_ESTATE_FINAL_INTERNAL_BACKEND_CERTIFICATION.md`, `real-estate-final-specification-closure-matrix.md` and `real-estate-final-cross-service-certification.md`. Statements below are historical evidence; where they say BLOCKED, PARTIAL, contract-only or not implemented, check the new reports.


This runbook prepares staging only. It is not evidence that a deployment happened. Never apply these commands to production or use a production DSN.

## Current schema23 repository preparation — November6

Drain the older Business API/worker before migration00023, apply the new runtime grants, then start a schema23-compatible immutable image. Older images do not write the new mandatory access evidence; rollback must use a compatible image or forward fix, preserving every guard and history. The current candidate needs additive migrations through00023 and the updated `scripts/database/business-operations-runtime-grants.sql`, applied by the authorised staging migrator to `business_operations_db` before replacing API/worker. Run the migrator's supported `up` and `status` operations and retain actual output; do not infer live status from disposable tests. Keep immutable audit, accepted stock/price, physical stay/folio and guest-history evidence. The new history consumer is `business-operations-guest-history-v1` on the existing Business stream, filtering `<prefix>.business.reservation.>`, `<prefix>.business.hospitality.stay.>` and `<prefix>.business.hospitality.folio.updated.v1`. Grant only the established Business stream/consumer permissions through the operator-managed NATS identity; no Owner root subjects or new scheduler are introduced.

The November6 audit still found only the five CI/image workflows, zero GitHub environments and no preauthorised rollout transport. No rollout was triggered. Last independently verified image is schema22 remediation commit `fff6c59f17300d0d8df9fad562de5f5fe74b2c57`, digest `sha256:5bb1b181d1a9faf4d29ce273898c0ad6e53a25aa699f2e11cc3676c1305332a6`. All five exact-SHA workflows passed. Schema23 must obtain its own immutable digest and exact-SHA checks. An operator rollout must smoke real typed guest→reservation→stay→folio→history flows, confirm pending/source-review counters, provider expiry/readback, quarantine repair and broker restart before claiming live readiness. Prefer a forward fix; any rollback must use a compatible immutable image and preserve schema/history. Historical section-specific certificates below are not a current rollout certificate.

Room source maintenance shares the existing minute worker cadence. Monitor `hospitality_room_cursors` retry/quarantine and OPEN `ROOM_SAFETY_REVIEW_REQUIRED` exceptions; unresolved sources hold affected pool exposure. Use the scoped/MFA exact version-and-digest reconciliation API after qualified source repair. Do not clear computed holds directly or remove immutable reports. Unknown physical vacancy additionally requires independent qualified-observation approval. No access device or payment success may be inferred from source consistency.

Access operations share the existing minute worker. Monitor `hospitality_access_jobs` pending/manual/dependency/retry/quarantine states and actual revocation observations. Perform qualified physical key/card handover and return smoke tests with disposable data. A configuration does not itself issue a guest credential. Register only a supported authenticated smart-access adapter with exact device/account ownership and authoritative original-key lookup; no provider is registered by default. Unknown outcomes remain unknown. Validate actual device revocation and credential expiry before claiming live provider readiness.

## Actual access boundary

Repository/Actions inspection found no authorised staging deployment transport, no registered self-hosted runner and no usable staging database/provider credentials. The existing Images workflow publishes immutable GHCR digests; the existing staging Compose describes API, worker and one-shot migration processes. No new SSH transport, VPS access, production secret or production workflow is introduced.

An authorised infrastructure operator must provide the staging database, service identities, NATS credentials/ACLs, provider configuration and an approved Actions deployment transport. This coding session does not access the VPS. After that operator-owned path exists, rollout should be triggered through the repository's staging-only GitHub workflow with environment protections and `github.ref == refs/heads/staging` enforced.

## Database provisioning

1. Confirm the endpoint is the authorised staging PostgreSQL cluster. Use a protected operator connection, not a service runtime credential.
2. Execute `scripts/database/business-operations-provision.sql` with `psql -v ON_ERROR_STOP=1`. It creates only `business_operations_db`, `cf_business_owner`, `cf_business_migrator` and `cf_business_runtime`; existing conflicting ownership/privileged roles cause failure. It does not replace another service database or assign passwords.
3. Set migrator/runtime credentials through the approved secret manager/GitHub environment mechanism. The migrator assumes `cf_business_owner`; API and worker use `cf_business_runtime`. Owner is NOLOGIN. Never commit credentials, DSNs, private signing keys or decrypted MFA material.
4. Apply the immutable image's `/app/migrate up` using the migrator connection; repeat `up`, inspect `status` and require `version == 23`. The effective database must be `business_operations_db`. A malformed or cross-service database configuration is rejected before migration and at application startup.
5. Apply `scripts/database/business-operations-runtime-grants.sql`. Confirm runtime cannot create schema objects, mutate immutable history, read Goose metadata, assume owner, or access other services' objects. Other services' database ACLs require their operators' independent verification; this script deliberately does not change those databases.
6. Verify actual staging connectivity, pooling, ownership and migration status with the real runtime/migrator credentials. Disposable CI success cannot substitute for this step.

Migrations are additive/forward-only. Do not run `down-to`, drop tables, recreate a staging database or delete audit history. Rollback uses a compatible immutable image plus a reviewed forward fix where necessary. The company-scope compatibility trigger preserves the prior account API's owner insertion during rollout; do not assume an earlier account-only image provides the new workforce/approval APIs.

## Configuration checklist

Use the existing staging service environment example. Required values include:

- Separate API account signing and service-auth keys, public-key registries and key IDs; register the business account issuer/public keys in the Gateway's trusted issuer configuration.
- At least 32 bytes of `BUSINESS_CODE_PEPPER`; 32 random encryption bytes encoded as base64 for `BUSINESS_MFA_KEY`; retired key maps retained through a planned rotation window.
- Runtime database secret for API/worker and separate migrator credentials. Compose uses separate `business-operations-migrate.env`, `business-operations-service.env` and `business-operations-worker.env`; populate these through the approved secret mechanism. Secret files referenced with `_FILE` require authorised mounts supplied by that mechanism.
- Verification/Notification internal URLs and reciprocal service-auth policy/keys for business-operations-service. No user private signing key is required by the worker.
- HTTPS `BUSINESS_INVITATION_ACCEPT_URL`; invitation tokens are delivered in the URL fragment and encrypted in durable jobs.
- Authenticated NATS/JetStream URL/credentials. Business publish ACLs cover canonical `realestate.business.>` plus retained legacy `realestate.business_operations.>`; verification consumption covers `realestate.verification.>`. API workers must not receive production credentials.
- Configured Notification delivery provider. Acceptance does not prove email/SMS delivery. Capacity-specific eligibility and legal representative assertions remain unavailable provider contracts; do not enable or fabricate those decisions.

## Controlled rollout through the authorised automation

Use the Business Operations digest from the **same final staging SHA** Images artifact. Set `BUSINESS_OPERATIONS_SERVICE_DIGEST=sha256:...` and retain the previous compatible digest. Do not use mutable tags as deployment identity.

The operator-approved workflow should validate staging-only environment/ref, pull the exact digest, run only the Business Operations migration process with the migrator secret, stop on migration failure, apply runtime grants, then replace only the Business Operations API/worker and the necessary Gateway configuration. Preserve other services and containers. Do not use a whole-stack destructive reset.

Post-deployment checks must verify `/health`, `/ready`, `/version`, reported commit, container user, worker health, actual database/migration ownership, signed Gateway routing, registration/login/MFA with disposable authorised test accounts, outbox publication and provider acceptance. Verify unknown/internal routes remain blocked at the Gateway. Record deployment/run URLs, exact image digest, migration status and timestamps.

For rollback, restore a compatible previously recorded digest through the same approved automation, verify schema/API compatibility and repeat readiness/smoke checks. A failed migration must not be followed by application rollout. No automatic destructive schema rollback is safe for immutable audit/session/approval state.

## Evidence currently available

Local isolated PostgreSQL provisioning was run twice successfully; fresh/repeated Goose migrations and runtime privilege checks passed. Runtime schema CREATE and audit UPDATE permissions are false. Local component tests use real PostgreSQL and disk-backed JetStream. On implementation commit `0e4e792`, Images successfully executed the additional container certification with real PostgreSQL/NATS containers, runtime permissions, registration/outbox publication, signed Notification contract fake, outage/recovery, restart and graceful shutdown. The final delivery SHA must still be checked separately in Actions; image publishing does not prove staging rollout.

Actual staging database provisioning, credentials, external-provider delivery, rollout, live smoke and rollback proof remain unverified until the authorised operator path is available. Production and main are outside this task.

Implementation certificate: all five workflows passed at `0e4e792`; Images run 41115860326 published and certified Business Operations digest `sha256:966bc07a44985e27bd5268481e49148fa1ecd69e0b84c0e4b3f30a2d2523f302`. This is image/test evidence, not a rollout. Use the independently verified final delivery SHA/digest when an authorised staging deployment path is available.

## Section 4 rollout addition

Apply migration 00005 using the existing owner/migrator process, then reapply
runtime grants before starting the new API/worker. Do not roll back by dropping
graph identities or history. Migration creates immutable new Owner role versions
only for eligible initial representatives with current unrestricted company
role-management authority; custom/limited staff roles retain their versions.
Configure independent `inventory:approve` reviewers and INVENTORY_RESTRUCTURE /
INVENTORY_MAPPING_CHANGE policies through Section 3 before reviewed changes.

Set `MEDIA_SERVICE_URL` for API and worker when the authenticated Media endpoint
is available. New property envelopes keep the specification's property.* types,
with Business transport subjects `realestate.business.property.*` to avoid the
Individual Owner stream's existing `realestate.property.>` reservation. Grant
only the established Business publish ACL; do not alter the Owner stream.

Post-rollout smoke additionally creates disposable draft property/unit identities,
checks scoped hierarchy/summary, previews a bounded import and verifies worker
restart recovery. Exercise signed property/Media references with an authorised
provider test case. Draft creation is not proof of KYB, operating-capacity,
property-authority or downstream reservation/lease/sale dependency certification.
The repository still has no preauthorised staging transport/environment; rollout
and real connectivity remain operator-owned and unverified.

Section 4 implementation certificate: all five workflows passed at `cc29eeb`
(Backend 41169209592; Images 41169209593), including all 20 Backend jobs and the
extended graph/import/container certificate. Implementation image digest:
`sha256:ce45c0e440ecb2a91321f19bc0084a9c00ecf89522c562f91282c9fc28f84ba5`.
The final delivery correction/evidence commit builds its own digest, verified
separately in the delivery response. Neither image publication nor these tests
establish an actual staging deployment.

## Sections 5–7 rollout addition

Apply additive migrations 00006–00007 then updated runtime grants using the existing authorised migrator before replacing API/worker. Retain previous compatible immutable digest; do not drop stock/rate/quote/provider histories. Provider registry/capability certification is operator-owned and unavailable by frontend API. Configure independent pricing/rate/publication/channel reviewers and exact high-risk policies.

Set `MARKETPLACE_SERVICE_URL` identically for API and worker only after the real Marketplace consumer validates business-supply.v1, reciprocal service keys, delegated organisation, idempotent projection commit and readback. Preserve `MEDIA_SERVICE_URL` and public Media authority. Preserve Business-only NATS subjects including `realestate.business.inventory.*`, `realestate.business.rate_plan.*`, `realestate.business.listing.*`, `realestate.business.channel.*`; do not change Owner root stream subjects.

Real CapacityAuthority is still unavailable; current commercial use must remain fail-closed until its owning Verification operation is provided/certified. OTA adapters remain disabled pending actual partner access and contract evidence. Section 9 reservation receipt quarantine is intentional dependency gating, not a live reservation engine.

Audit on 2026-10-31 again found no GitHub environments, no self-hosted runners and no deployments. No deployment transport, secret or VPS access was introduced. Final SHA/image/CI evidence is in the Sections 5–7 combined certificate and delivery response. Operator must prove actual staging DB/ACL/migration status, signed commercial smoke, provider pause/readback, worker recovery and compatible rollback via operator-approved staging automation once supplied. Image publication alone never establishes deployment.

Connection authority hardening: forward-only migration `00007_channel_connection_authority.sql` persists the operation list from the signed provider credential proof. Every capability requires both provider certification and a grant to that particular connection. Existing connections default to no grants until real revalidation. `TestBusinessCommercialProviderCertificationCannotExpandCredentialAuthority` proves registry certification cannot authorize polling/webhook intake with a narrower credential. Current Goose schema version is **7**; migration 00006 remains unchanged.

Sections 5–7 runtime implementation certificate: `cd03e9e19886ae762451334961279428a2870b62`, all five workflows passed, schema 7, 152 race tests; Business digest `sha256:23a740645bbe1be8017aa84ca86404003d9caaf4def0224041fac9cce5bfdf09`. Use the exact final handoff SHA/digest verified in the delivery response if an authorised operator rollout is later established. Staging remains unverified and no deployment was triggered.

## Fiscal-detail rollout safety (schema19)

Apply migration00019 through the existing migration image/process before the corresponding API/worker. Grant runtime SELECT/INSERT only on immutable fiscal reviews using the versioned runtime-grants script. The existing maintenance worker backfills original retained sources under organisation locks. Monitor `FISCAL_SOURCE_REVIEW_REQUIRED` exceptions and use the scoped fiscal-review/compensating-adjustment APIs for qualified correction. Never edit retained quotes, gross postings, audit or historical closing reports. Missing legacy attribution is intentionally not certified automatically. An application rollback must retain migration19 and use an image compatible with its fiscal-close gates, or pause closing while applying a forward fix. No live migration or rollout was performed by this agent.

## Controlled day automation rollout (schema20)

Apply00020 and the runtime-grants script before starting the matching API/worker image. The default is manual; do not create a policy merely to obtain a green smoke result. An authorized operator may capture a narrow independently reviewed policy after verifying actual property timezone/cutoff and live source readiness. Inspect policy/run readbacks, blocked exceptions, source-review/quarantine and service-owned history. Disable immediately with a new MANUAL policy or append-only revocation if needed; old policy fallback is forbidden. Repair source failures and issue a new approved current policy before retrying a quarantined property. Rollback must stop the new worker before using a compatible prior image, preserve the additive schema/history and retain pending outbox events. No live staging rollout was performed.

## Arrival automation rollout (schema21)

Apply00021 and runtime grants before the matching API/worker. Default accepted terms and operator policy remain manual. Do not retroactively edit accepted snapshots to enable automation. Any policy must be independently approved against actual source contracts, property scope and cumulative gross exposure. Verify service-owned no-show history, retained/released canonical stock, absent physical stays, pending remedy references and encrypted operator Notification outbox. Customer delivery and Payment execution require their own real readbacks. Disable with current scoped MFA/revocation or a new MANUAL policy; retain all runs and source-review evidence. No live rollout was performed.

## Annex D lifecycles (schema38) and first-party Marketplace receiver

Apply `00038_annex_d_lifecycles.sql` (additive: 45 new governed tables, no change to existing rows) and re-run `scripts/database/business-operations-runtime-grants.sql` before starting the matching Business API/worker image. Behaviour changes on deploy: tenancy activation needs a signed agreement version; commercial lease commencement needs a signed lease agreement; construction milestone certification needs a certified progress certificate; financing submission needs a current data-sharing consent. Existing in-flight records must complete these steps before their next transition. The worker begins rent due/overdue, warranty, service-contract, credential, consent, FX and benchmark sweeps immediately.

marketplace-service now ships `api` and `migrate`: provision `marketplace_db`, run `/app/migrate up`, start `/app/api` with `DATABASE_URL`, `SERVICE_AUTH_KEY_ID`, `SERVICE_AUTH_PRIVATE_KEY` and `SERVICE_AUTH_TRUSTED_KEYS` containing the business-operations-service public key. Then set Business `MARKETPLACE_SERVICE_URL` for API and worker and trust the marketplace key in Business. Readiness: `GET /ready` (PostgreSQL ping). Rollback: stop Business Marketplace sync (unset `MARKETPLACE_SERVICE_URL`), keep `marketplace_db` (append-only commands are the audit record). No live rollout was performed.
