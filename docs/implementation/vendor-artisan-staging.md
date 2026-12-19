# Vendor & Artisan staging handoff

The [strict commit report](vendor-artisan/final-backend-certification.md) determines the release status. A pending workflow means CI_PENDING. The files describe a prospective staging deployment. No host has been changed. Keep the existing database, issuer and service identity as described in [the compatibility plan](../architecture/VENDOR_ARTISAN_COMPATIBILITY.md).

## Offline checks

Run `make provider-check` at the repository root with the Python dependencies used by Contracts. Set `PYTHON=python` on systems where the command is named python. The target needs no credentials and performs no deployment.

The Provider source module and container use `vendor-artisan-service`. The current digest variable is `VENDOR_ARTISAN_SERVICE_DIGEST`. Older manifests use `ARTISAN_SERVICE_DIGEST`. Keep each artifact with its matching Compose revision and image repository. Never substitute a digest from one repository into the other. The runtime account and broker subject permissions remain under `artisan-service`. Both public prefixes route to `artisan-api`.

1. Use a clean staging checkout. Run `python scripts/ci/check-provider-staging.py`. The check reads the committed templates and catalogue only. Verify the five workflow conclusions for the same commit, then check the commit header of the Images artifact and pass its image-digests.env as the script's sole argument. Do not mix builds.
2. Compare the inventory with the release candidate. There are 12 images, 11 database owners, 11 API processes, 11 workers, 11 migrations, one catalogue task, one gateway and three infrastructure services. Compose uses 38 entries. The API and worker share a digest with their migration. The catalogue task reuses the Artisan image.
3. Validate a rendered configuration with `docker compose --env-file .env config --quiet` from infrastructure/docker/staging on a protected validation machine. Never print the expanded environment to CI. The development check used the Compose Go parser with dummy digests and skipped resolution of private files. It did not start containers.
4. Review the [generated inventory](vendor-artisan-inventory.json) for all eleven migration ranges, filenames, LF-normalized SHA-256 values, Provider table introductions, routes, event schemas, sweep calls and durable names. Versions start at 1. Run `python scripts/contracts/render_provider_inventory.py --check` to detect drift.
5. Collect evidence using `python scripts/ci/provider-evidence.py FULL_STAGING_SHA OUTPUT_DIRECTORY` with a read-only GitHub CLI session. Use a clean checkout of that SHA. The script downloads the image manifest and writes per-commit JSON outside the checkout. It exits unsuccessfully for any missing, incomplete or failed gate. For final handoff append `--require-complete` to enforce all 428 groups, 43 journeys and 133 paragraphs from the original Artisan source, their named test results, load scenarios, exception queues and outbox evidence. Open the SHA-named Markdown report for workflow links, verified digests, matrix status and named test results. Inspect `review_gaps` and individual timings in the matching JSON. A passing result still requires internal journey review.

To inspect a migration change, use the service integration tests with an isolated PostgreSQL instance. From services/vendor-artisan-service, set CF_WRITE_PROVIDER_CATALOGUE to 1 locally and run `go test -count=1 -run '^TestProviderDatabaseCatalogue$' ./tests/integration`. Clear the flag, review the generated [database catalogue](vendor-artisan/database-catalogue.md) and rerun. CI always compares the migrated database with the committed document. The test only reads schema metadata.

After regenerating the service contracts, run `python scripts/contracts/render_provider_inventory.py`, `python scripts/contracts/render_provider_operations.py` and `python scripts/contracts/render_provider_matrix.py`. Each supports `--check`. The [operation index](vendor-artisan/api-event-worker-inventory.md) checks registration parity, including the shared account routes. The matrix lists the tests for each requirement and journey. The evidence collector reads the mapping from the candidate commit and matches the Go package and test name to the backend artifacts. Missing, skipped and failing tests require review.

## Provisioning boundaries

Use the separate templates under infrastructure/docker/service-env. Each database needs its own runtime credentials. The new one-shot jobs read a database URL file. Keep runtime roles separate from roles that can alter schemas. Use read-only secret mounts with ownership appropriate to the image's non-root UID. Never copy a filled file to the repository. The Provider directory is vendor-artisan and the connection still targets artisan_db. Supply the OTP key to both processes. Configure business-operations key paths within its own mount.

Gateway must trust the existing artisan-service Ed25519 issuer for the Artisan domain and the common audience. Both public upstream names resolve to artisan-api. Give each caller its own service signing key. Install only the public keys of authorized peers at the recipient. Rotate keys by adding the new public key first, switching the signer, verifying both prefixes and retiring the old key after the longest valid token and clock allowance. Never forward a user token as an internal service credential. Expose only the gateway loopback port to the approved TLS reverse proxy.

Provision broker.env with distinct random URL-safe credentials for each worker. The username is the service name including the service suffix. Place its authenticated broker URL in that worker's NATS_URL or NATS_URL_FILE. Never set both. Use the realestate prefix. Match gateway REDIS_PASSWORD to the cache. Staging broker.conf limits publish subjects, stream management, consumer names and service reply inboxes. Changes to stream ownership or consumer names require corresponding ACL review. Provider durables consume Business Operations, Owner, Verification, Media and Admin financial policy events. Verification and Media transitions can end a grant. A delayed positive event cannot grant access. Admin fee updates invalidate previews. Payment owns resolution of approved rates. Restarting a worker must preserve acknowledged offsets and processed event IDs.

## Migration, smoke checks and recovery

Before any separately authorized deployment, back up every affected database and JetStream storage. Record versions, row counts, catalogue digest, oldest pending outbox entry and consumer offsets. Restore to a disposable environment and test legacy sign-in and work records there. Run migrate up for each service. Inspect the Provider catalogue with `/app/migrate catalogue --dry-run` and compare the pinned checksum before the apply task. A catalogue import does not approve any publication policy.

Check the API and worker probes from inside the private network. Investigate any database or broker readiness failure before routing traffic. Test a read through each gateway prefix, verify revoked tokens fail and confirm internal endpoints are unreachable publicly. Exercise a sandboxed paid order, duplicate operation, delivery discrepancy, hold release and settlement readback. Inspect worker retry queues and blocked commands, verify terminal records and reconcile stock against movements and Payment against its own ledger. Preserve references for any unresolved delivery, payout, invoice or refund. Never replay a money operation under a new key to clear an unknown result.

For rollback stop ingress for affected writes, quiesce consumers, preserve audit and pending messages, then restore the last certified binaries by digest with compatible additive schema. Do not downgrade populated tables with destructive down migrations. If restoration is essential, use a coordinated recovery point, reconcile externally confirmed operations before replay and verify original IDs, offsets, totals and access decisions. No restore of a live environment is authorized.

## Repairing delivery exceptions

Check unpublished rows by producer, event ID, dead timestamp, attempts, retry time and lease. Distinguish delayed retries from permanent failures. Resolve the cause and reconcile the destination before approving any retry. Admin reads the signed reconciliation status, then a different MFA-authenticated reviewer confirms the exact failure, reason and command. The Provider commits the command receipt and requeues the original unpublished event atomically. Verify publication and the destination effect separately. If the Admin command is BLOCKED, reconcile the command receipt with the target before opening a fresh review. Never clone the payload, replace its event ID or edit balances in SQL.

The restore test uses a real custom-format PostgreSQL dump and a second empty disposable database. It applies the migration runner and catalogue again, compares legacy identity and work, then replays an already processed Owner event. It does not cover recovery of a deployed database or broker.

## External activation register

| Capability | Staging boundary | Evidence needed before separate activation |
| --- | --- | --- |
| Collections, custody, transfers and Paystack | Live switches off. Controlled rail for tests | Approved merchant, legal entity, limits, settlement, refund and incident rehearsal |
| KYB, registry, licences, permits and insurance | Verification decisions and test sources | Authorized provider, privacy terms, expiry, revocation and appeal |
| CF Meet | No live credentials | Signed participant mapping, access revocation, provider contract and audit |
| Karryam, maps and routing | Injected carrier double only | Agreed API, signed delivery evidence, address handling and fee responsibility |
| Email, SMS, WhatsApp and push | Staging Compose explicitly disables email, SMS and push. No live WhatsApp | Separate approved channel and opt-in. OTP delivery requires a controlled channel before interactive smoke tests |
| AI, pricing, commercial fee plans and tax | No automatic external decisions | Policy approval, consent, versioning and finance reconciliation |
| Staging deployment and production promotion | Neither authorized | Exact commit, five successful workflows, digest manifest, internal journey evidence and explicit approval |

The earlier PM S15-04, J08 and J10 deferral does not waive Vendor-related internal refund and J10 readback checks. Technical doubles do not certify live providers.
