# Staging VPS deployment plan (all services)

> **Superseded** by the [deployment runbook](../implementation/system-closure/DEPLOYMENT_RUNBOOK.md).
> This plan was written before Property Operations replaced the Owner and Business services,
> and its digests are old. Kept as history; do not follow it.

Status: **planned, never executed.** Nothing in this document has been applied to the VPS.
It records what a full staging deployment of the Real Estate backend needs, so it can be
done in one pass when the deployment is scheduled.

Read with:

- `infrastructure/docker/README.md`: images, process model, secrets and Compose conventions
- `docs/implementation/property-manager-staging-readiness.md`: Property Manager environment variables and data
- `docs/implementation/business-operations-staging-readiness.md`: Business Operations specifics
- `docs/product/individual-owner/DATABASE_PREREQUISITES.md`: the Owner `btree_gist` prerequisite

## 1. Certified images

CI builds one image for each component (`.github/workflows/images.yml`). The digests below
were certified green on `staging` at `6f8115a`. The later commits up to `ba49b9e` change
documentation only.

| Component | Digest |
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

If code changes before the deployment, take the digests from the `image-digests` artifact of
the green Images run on the commit being deployed. Never use a floating tag.

## 2. What the staging stack has today

`infrastructure/docker/staging/docker-compose.yml` runs:

- api-gateway;
- business-operations, verification, media-document and notification (each as migrate, API and worker);
- NATS, Redis and ClamAV.

| Component | In the staging Compose | Service env template | Work needed |
|---|---|---|---|
| api-gateway | yes | yes | add routes and JWKS for the new upstreams (below) |
| business-operations-service | yes | yes | set `PROPERTY_MANAGER_SERVICE_URL`, new digest |
| verification-service | yes | yes | add `PAYMENT_SERVICE_URL`, new digest |
| media-document-service | yes | yes | new digest |
| notification-service | yes | yes | new digest |
| individual-owner-service | pending overlay (`individual-owner.pending.yml`) | yes | approve and include the overlay; `btree_gist`; set `PROPERTY_MANAGER_SERVICE_URL` |
| payment-service | no | yes | add migrate, API and worker; provider double on staging |
| property-manager-service | no | **no** | add migrate, API and worker; new env template |
| admin-service | no | **no** | add migrate, API and worker; new env template; bootstrap admins |
| artisan-service | no | **no** | add migrate, API and worker; new env template |
| professional-services-service | no | **no** | add migrate, API and worker; new env template |
| marketplace-service | no | **no** | add migrate, API and worker; new env template |

Every new entry follows the pattern already used in the Compose file:

- the image is pinned by digest;
- the container is read-only, runs as non-root, has all capabilities dropped and sets `no-new-privileges`;
- each service has its own secrets mount from `${SECRETS_DIR}/<service>`;
- the `<svc>-migrate` job must succeed before the API and worker start;
- the API and worker share the backend network;
- only the gateway is published, on `127.0.0.1`.

## 3. Databases

There is one PostgreSQL database per service, each with its own role. No service may reach
another service's database.

| Database | Service | Latest migration |
|---|---|---|
| `verification_db` | verification-service | 00004 |
| `media_document_db` | media-document-service | 00001 |
| `notification_db` | notification-service | 00008 |
| `individual_owner_db` (needs `btree_gist`) | individual-owner-service | 00030 |
| `business_operations_db` | business-operations-service | 00047 |
| `payment_db` | payment-service | 00007 |
| `property_manager_db` | property-manager-service | 00024 |
| `admin_db` | admin-service | 00005 |
| `artisan_db` | artisan-service | 00004 |
| `professional_services_db` | professional-services-service | 00004 |
| `marketplace_db` | marketplace-service | 00006 |

Each image runs `/app/migrate up`; the Owner image also has `/app/migrate preflight`.

## 4. Secrets and environment

Never commit secrets. Provision `${SECRETS_DIR}/<service>.env` (mode 0600) from the
templates in `infrastructure/docker/service-env/`.

Every service needs:

- `DATABASE_URL` or `DATABASE_URL_FILE`;
- `NATS_URL`, plus `NATS_SUBJECT_PREFIX=realestate` (payment-service defaults to `cf.realestate`, so set it explicitly there);
- service-to-service keys: `SERVICE_AUTH_KEY_ID`, `SERVICE_AUTH_PRIVATE_KEY(_FILE)`, `SERVICE_AUTH_TRUSTED_KEYS(_FILE)`. Generate them with `go run ./shared/go/cmd/cf-keygen -service <name> -kid <name>-YYYY-MM`, and add each caller's public key to the trusted keys of every service it calls;
- the user-token keys of the service's own domain, if it issues sessions: `USER_TOKEN_KEY_ID`, `USER_TOKEN_PRIVATE_KEY`;
- optionally `OTEL_EXPORTER_OTLP_ENDPOINT`.

Variables specific to each service:

| Service | Variables |
|---|---|
| property-manager-service | see `docs/implementation/property-manager-staging-readiness.md`: `NOTIFICATION_SERVICE_URL`, `VERIFICATION_SERVICE_URL`, `MEDIA_SERVICE_URL`, `INDIVIDUAL_OWNER_SERVICE_URL`, `BUSINESS_OPERATIONS_SERVICE_URL`, `PAYMENT_SERVICE_URL`, `PAYMENT_LEGAL_ENTITY`, `ADMIN_SERVICE_URL`, `ARTISAN_SERVICE_URL`, `PROFESSIONAL_SERVICES_SERVICE_URL`, `PM_INVITATION_ACCEPT_URL`, `PM_SWEEP_INTERVAL` |
| business-operations-service | as its template, plus `PROPERTY_MANAGER_SERVICE_URL` |
| individual-owner-service | as its template, plus `PROPERTY_MANAGER_SERVICE_URL` and `PAYMENT_WALLET_SERVICE_URL` |
| admin-service | `PROPERTY_MANAGER_SERVICE_URL`, the URLs of the services it decides cases for, bootstrap admin accounts with TOTP |
| marketplace-service | `PROPERTY_MANAGER_SERVICE_URL` |
| verification-service | `PAYMENT_SERVICE_URL` (beneficiary attestation) |
| artisan-service | `VERIFICATION_SERVICE_URL`, `MEDIA_SERVICE_URL` |
| payment-service | provider double on staging; `PAYSTACK_SECRET_KEY` and `PAYSTACK_PUBLIC_KEY` only when the live provider is activated |

On staging, leave `CFMEET_API_BASE_URL` and the other CF Meet variables empty. Communication
contexts then stay `PENDING_AUTHORITY`.

## 5. Data that must exist after migration

- An approved `MANAGER_FEE` financial policy at payment-service (Admin maker-checker with
  MFA), with individual-owner-service and business-operations-service as evidence services.
  Without it no manager fee can be paid.
- The notification templates that the notification-service migrations seed (00001–00008).
- Bootstrap admin accounts in admin-service (TOTP enrolled), to decide cases and policies.

## 6. Order of execution

1. **Preflight (read only).** Record the running containers and digests, free disk space, the
   PostgreSQL version and the backup status. Keep the current Compose files and `.env` as the
   rollback point.
2. **Back up** every existing database. Check that the backup restores.
3. **Create the new databases and roles.** Run `CREATE EXTENSION IF NOT EXISTS btree_gist;`
   in `individual_owner_db`.
4. **Write the secrets:** the new env files, generated keys and trusted-key sets.
5. **Update Compose:** add the services from section 2 and set every digest from section 1.
   Render the result with `docker compose config` and review it.
6. **Migrate and start in dependency order:**
   1. NATS, Redis and ClamAV;
   2. verification, media and notification;
   3. payment;
   4. admin;
   5. owner, Business, artisan, professional services and marketplace;
   6. property-manager;
   7. the gateway, last.
7. **Smoke test through the gateway:**
   - `/health` and `/ready` for every service;
   - passwordless PM sign-in code delivered;
   - an owner, Business and PM read;
   - a payment-double checkout.
8. **Roll back if anything fails:** restore the previous Compose and `.env`. Restore the database
   backups only if a migration damaged data; migrations only add.

## 7. Out of scope until activated

| Item | State on staging |
|---|---|
| Live payment provider | provider double; live keys and settlement attestation pending |
| CF Meet | not configured; contexts `PENDING_AUTHORITY` |
| Smart-lock / access devices | PM stores references only |
| Production | promotion only via `.github/workflows/promote.yml` from certified staging digests |

## 8. Access

Deploy over SSH with a key; never share a password. A deploy key pair named
`cf-staging-deploy` already exists on the developer machine. Its public half must be in the
deploy user's `~/.ssh/authorized_keys` on the VPS.
