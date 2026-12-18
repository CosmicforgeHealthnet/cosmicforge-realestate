# Vendor & Artisan staging handoff

Status is PARTIAL. The files describe a prospective staging deployment. No host has been changed. Keep the existing database, issuer and service identity as described in [the compatibility plan](../architecture/VENDOR_ARTISAN_COMPATIBILITY.md).

## Offline checks

1. Use a clean staging checkout. Run `python scripts/ci/check-provider-staging.py`. The check reads the committed templates and catalogue only. Verify the five workflow conclusions for the same commit, then check the commit header of the Images artifact and pass its image-digests.env as the script's sole argument. Do not mix builds.
2. Compare the inventory with the release candidate. There are 12 images, 11 database owners, 11 API processes, 11 workers, 11 migrations, one catalogue task, one gateway and three infrastructure services. Compose uses 38 entries. The API and worker share a digest with their migration. The catalogue task reuses the Artisan image.
3. Validate a rendered configuration with `docker compose --env-file .env config --quiet` from infrastructure/docker/staging on a protected validation machine. Never print the expanded environment to CI. The development check used the Compose Go parser with dummy digests and skipped resolution of private files. It did not start containers.
4. Review the migration inventory before changing any database. For this checkpoint the highest versions are Admin 10, Artisan 75, Business Operations 50, Individual Owner 32, Marketplace 14, Media 1, Notification 10, Payment 9, Professional Services 5, Property Manager 25 and Verification 5. All start at version 1. Check later commits for additions.

## Provisioning boundaries

Use the separate templates under infrastructure/docker/service-env. Each database needs its own runtime credentials. The new one-shot jobs read a database URL file. Keep runtime roles separate from roles that can alter schemas. Use read-only secret mounts with ownership appropriate to the image's non-root UID. Never copy a filled file to the repository. The Provider directory is vendor-artisan and the connection still targets artisan_db. Supply the OTP key to both processes. Configure business-operations key paths within its own mount.

Gateway must trust the existing artisan-service Ed25519 issuer for the Artisan domain and the common audience. Both public upstream names resolve to artisan-api. Give each caller its own service signing key. Install only the public keys of authorized peers at the recipient. Rotate keys by adding the new public key first, switching the signer, verifying both prefixes and retiring the old key after the longest valid token and clock allowance. Never forward a user token as an internal service credential. Expose only the gateway loopback port to the approved TLS reverse proxy.

Provision broker.env with distinct random URL-safe credentials for each worker. The username is the service name including the service suffix. Place its authenticated broker URL in that worker's NATS_URL or NATS_URL_FILE. Never set both. Use the realestate prefix. Match gateway REDIS_PASSWORD to the cache. Staging broker.conf limits publish subjects, stream management, consumer names and service reply inboxes. Changes to stream ownership or consumer names require corresponding ACL review. The two retained Provider durables read the Business Operations and Owner streams. Restarting a worker must preserve acknowledged offsets and processed event IDs.

## Migration, smoke checks and recovery

Before any separately authorized deployment, back up every affected database and JetStream storage. Record versions, row counts, catalogue digest, oldest pending outbox entry and consumer offsets. Restore to a disposable environment and test legacy sign-in and work records there. Run migrate up for each service. Inspect the Provider catalogue with `/app/migrate catalogue --dry-run` and compare the pinned checksum before the apply task. A catalogue import does not approve any publication policy.

Check the API and worker probes from inside the private network. Investigate any database or broker readiness failure before routing traffic. Test a read through each gateway prefix, verify revoked tokens fail and confirm internal endpoints are unreachable publicly. Exercise a sandboxed paid order, duplicate operation, delivery discrepancy, hold release and settlement readback. Inspect worker retry queues and blocked commands, verify terminal records and reconcile stock against movements and Payment against its own ledger. Preserve references for any unresolved delivery, payout, invoice or refund. Never replay a money operation under a new key to clear an unknown result.

For rollback stop ingress for affected writes, quiesce consumers, preserve audit and pending messages, then restore the last certified binaries by digest with compatible additive schema. Do not downgrade populated tables with destructive down migrations. If restoration is essential, use a coordinated recovery point, reconcile externally confirmed operations before replay and verify original IDs, offsets, totals and access decisions. No restore of a live environment is authorized.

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
