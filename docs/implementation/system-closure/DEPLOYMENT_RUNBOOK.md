# Deployment runbook

For the first staging server and later for production. Nothing here has been run
against a server. Staging and production each need their own approval; so do the
takeover of old property data and every live provider.

## 1. What runs

`infrastructure/docker/staging/docker-compose.yml` and `…/production/docker-compose.yml`
hold the same 35 services from eleven images: for each of the ten backend services a
migration, an API and a worker; the vendor catalogue step; the gateway; the message
broker, the cache and the malware scanner. `scripts/ci/production_stack.py --check`
keeps the two files alike.

Outside the stack, to be prepared by the operator:

| Need | Detail |
|---|---|
| PostgreSQL | Ten databases, one for each service, each with its own login; migrations use a login of their own where the template has one. `property_operations_db` needs `CREATE EXTENSION btree_gist` by an administrator first |
| Connections | About 240 for one copy of every process with the default limits. Set `max_connections` to 300 or more, or lower `DB_MAX_CONNS`, or use several servers |
| File store | A private S3-compatible bucket with versioning, encryption and browser upload (CORS) for the client's address |
| Address | A reverse proxy with a certificate in front of `127.0.0.1:${GATEWAY_PUBLISH_PORT}`. Nothing else is published |
| Mail and SMS | Resend for email, Termii for SMS. Both are off until their file in `infrastructure/docker/activation` is added: [email](../../deployment/email-resend.md). **Without one nobody can sign in** |
| Payments | A merchant in the CosmicForge Pay sandbox: [guide](../../deployment/cosmicforge-pay.md). The stack starts without it and then takes no payments. No Paystack account is needed |
| Outgoing access | Resend, Termii, the file store, the scanner's signature mirror, CosmicForge Pay |

## 2. Before

1. One commit of `staging` with every required workflow green:
   `python3 scripts/ci/provider-evidence.py <sha> <folder> --require-complete --profile property-operations`. It also
   writes the eleven image digests. Production takes the digests that staging ran.
2. Secrets in `${SECRETS_DIR}`, mode 0600, from `infrastructure/docker/service-env/*.example`.
   Keys: `go run ./shared/go/cmd/cf-keygen -service <name> -kid <name>-YYYY-MM`. Each service
   trusts the public keys of its callers; the gateway trusts the token keys of the
   account services.
3. Copy `.env.example` to `.env`, fill in the digests and `REDIS_PASSWORD`; `broker.env` apart.
4. `docker compose config --quiet` must pass.
5. **Back up every existing database and restore the backup somewhere else.** Removing
   the old passwords cannot be undone: going back to a version with passwords needs
   that backup.

## 3. Start

In this order; each line waits for the one before.

| # | Start | Check |
|---|---|---|
| 1 | Databases, extension, logins | A login of one service cannot open another's database |
| 2 | `nats`, `redis`, `clamav` | Healthy; the scanner needs some minutes for its signatures |
| 3 | Verification, Media, Notification, Payment: migration, API, worker | `/ready` answers 200 |
| 4 | Admin | `/ready` |
| 5 | Property Operations, see below | `/ready` |
| 6 | Vendor and Artisan with `artisan-catalogue`, Professional, Property Manager, Marketplace | `/ready`; the professional details are in its [release runbook](../professional-services/RELEASE_RUNBOOK.md) |
| 7 | `api-gateway` | `/health` and `/ready` through the public address |

`property-operations-migrate` refuses to start while
`PROPERTY_OPERATIONS_CUTOVER_CONFIRMATION` is empty. On a new installation without old
property data, an approved operator sets it as the
[cutover guide](../property-operations-consolidation/cutover-and-rollback.md) says.
**With old data, follow that whole guide**: stop writing first, rehearse on
PostgreSQL 18, compare the counts, then switch.

## 4. First people and rules

1. One person registers at `/api/v1/admin/auth/register` and confirms the code.
2. `docker compose run --rm admin-migrate /app/migrate first-supervisor <email>`. It works
   once, only while nobody manages staff, and is recorded.
3. That person signs in, sets up the second factor and appoints the others, with the
   least each needs. Money and policies need two different people.
4. Financial policies for every payment category in use, with author and approver.
   Without one for the manager's fee, for example, that fee cannot be paid.
5. Verification rules, trades and regions, passport policies.

## 5. Try it

Through the public address, with people made for the test:

1. Register, receive the code, sign in, sign out; once by phone, once by email.
2. Open a company, invite somebody, switch the workspace.
3. Upload a file until `READY`; upload the harmless EICAR test file, which must be
   `REJECTED`; one model of nearly 500 MB.
4. Submit a verification, decide it in Admin, publish a property, find it in Marketplace.
5. One payment in the CosmicForge Pay sandbox, its callback, one refund. Stop the Payment
   worker during a second payment and start it again: one receipt, not two.
6. A token of one app must be refused by another; another company's record must be `404`.
7. Restore last night's backup elsewhere and compare the counts.

## 6. Production

**Promotion is closed and stays closed until the owner authorizes it.**
`.github/workflows/promote.yml` still asks for the twelve images of the old layout and
refuses the eleven of today. Everything before that decision is done:

| Prepared | Proven by |
|---|---|
| Stack, broker accounts and settings, written from the staging files | `scripts/ci/production_stack.py --check` in the Contracts workflow |
| The settings, with secrets laid out as in `service-env/*.example`, start all 21 programs of the eleven images in production mode, with the production broker accounts | `TestProductionConfigurationStarts` in the Backend workflow |
| Production refuses the sandbox verification provider, a scanner that scans nothing, captured messages, live payment switches, a test payment account and missing keys | the same test |
| The eleven digests of a commit fit the stack | `scripts/ci/production_release.py` in the Images workflow, for every staging commit |

To prepare the settings of a release (this sets no tag and starts nothing):

```bash
python3 scripts/ci/production_release.py image-digests.env <staging sha> production.env
```

What is left is a decision and an environment, not development:

1. **Authorization** of the owner to open promotion for the eleven images. The
   [topology review](../property-operations-consolidation/staging-topology-review.md) names what
   they review: the names, the digests, the whole list and these files. The profile
   `property-operations` must not be passed to the workflow before that.
2. **Infrastructure**: server, addresses, certificates, ten databases with backups, file
   store, secrets, alert receivers.
3. **Proof on staging** first: a deployment, the first people and rules, monitoring, a
   penetration test, load on the real machines.
4. `VERIFICATION_PROVIDERS=manual-review` until a provider is chosen; `NOTIFY_*` by the
   [email guide](../../deployment/email-resend.md), without which nobody can sign in.

Then: run the workflow with the certified commit and digests. It needs the approval of
the `production` environment, checks the evidence again, rebuilds nothing and prints the
digest block for `.env`. Then sections 2 to 5 on the production server. Live money is a
change of its own after finance certifies it.

## 7. Going back

| Situation | Action |
|---|---|
| A migration failed | Its step was rolled back. Repair and run it again; do not start the new API |
| The new version misbehaves, the tables are still compatible | The digests from before, same databases |
| The version before cannot read the new tables | Repair forward. Or restore the backups of **all** databases of the same moment, and accept the loss of everything since: a decision of the owner, not of the operator |
| One provider misbehaves | Remove its setting and restart that service; the rest goes on |
| A key leaked | New key beside the old, public part to all who trust it, switch, remove the old |

Never edit an applied migration, a journal, an audit row or a payment by hand. After a
restore, run the checks of [DATA_AND_RECOVERY.md](DATA_AND_RECOVERY.md) for references
between databases.

## 8. Watching

- `/ready` of each service; from Admin `GET /platform/health` shows all of them.
- `infrastructure/monitoring` holds collector, alerts, probes and one dashboard for all
  services. How to start it and what to do for each alert: [monitoring.md](../../deployment/monitoring.md).
- The database servers and the file store run outside the stack; watch their disks and
  backups there.
- Every night: backup of ten databases and the file store. Every month: a restore.
