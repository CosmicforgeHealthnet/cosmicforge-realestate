# Migration and rollback

## Recovery boundary

Use the [compatibility decision](../../architecture/VENDOR_ARTISAN_COMPATIBILITY.md), [schema catalogue](database-catalogue.md) and [migration manifest](../vendor-artisan-inventory.json). The manifest lists the ordered files and their SHA-256 values after LF normalization for every database owner. The release identity is the full staging commit plus its twelve immutable image references. Treat the API, worker, migration binary and catalogue task for the Provider as a single version. The user token issuer, broker producer and internal service identity remain artisan-service. The database remains artisan_db.

## V5.0 reconciliation

Provider 205 retains insurer work and event references. Version 206 binds consent versions to communication grants. Version 207 records renewal delivery decisions and 208 classifies trade certifications and equipment evidence. Marketplace 20 adds verified claim notices to its existing leased alert queue. Notification 16 adds two templates and 17 adds scoped consent. Apply Notification first, then Provider and Marketplace with workers paused. The original issuer and broker subjects stay unchanged.

Do not remove evidence, consent grants or queued decisions to make a downgrade succeed. A populated rollback needs the protected recovery point and reconciliation of any later commitments. Restore the matching queue offsets and all affected services together.

## Before a separately authorized rollout

1. Confirm that the five workflows passed at the release SHA. Record the last working digests, database versions, domain public key identifiers, ACL configuration and broker stream offsets. Preserve protected backups outside the checkout.
2. Quiesce writes and capture compatible recovery points for all affected databases and JetStream storage. Reconcile held quantities, outstanding payment references, unresolved remedy commands and each producer's pending and dead counts. A backup is usable only after restoring into a disposable environment and checking the recorded data.
3. Rehearse each migration using the service's own role and client versions. Never substitute a Runtime credential for a migration credential. The [staging Compose file](../../../infrastructure/docker/staging/docker-compose.yml) lists dependencies and one-shot jobs. No process may migrate another service's tables.
4. Check gateway signed session forwarding and both public prefixes. Use the same Provider API and worker key mounts. Verify issuer, service audience and actor scope at each receiver before allowing writes.

## Migration checks

- Start from an empty disposable database and separately from populated Artisan version 4. Compare the legacy identity, account mapping, quote, work, evidence and warranty identifiers. No automatic Vendor authorization is allowed.
- Run the Provider migration binary with up, then inspect catalogue --dry-run. Compare the pinned [checksum](../../../services/vendor-artisan-service/catalogue/provider-taxonomy-1.1.0.sha256) before catalogue --apply. Repeat the import. The second application must add zero nodes. Expect 1,455 canonical nodes including 17 departments, 122 categories and 1,089 leaf types. The import grants no permission to publish.
- Run `migrate legacy --verify` after the upgrade and again in the restored copy. Compare the reported account count to the pre-upgrade version 4 count, and compare the two aggregate hashes. Migration 5 copies the original population in one transaction. Migration 106 seals the existing mapping in pages of 1,000 ordered IDs. A later registration is outside that population. An interrupted migration can be retried from its last committed version. A missing, extra or altered mapping stops verification. Investigate discrepancies against the protected backup before allowing writes. The seal cannot detect a mapping already missing at version 106 without the independent baseline.
- Verify API and worker readiness, consumer ownership and prefixes. Use a disposable legacy identity to confirm existing work remains visible and a revoked session is denied. Compare the observed schema and check replay of an already processed event. Test closure, held funds and active agreements before re-enabling new work.

## Failure and rollback decisions

| Failure | Authorized recovery procedure after deployment approval |
| --- | --- |
| Validation or readiness fails before traffic | Leave ingress closed. Record the first failing version, detached service and pending task. Correct the cause and repeat validation from the same recovery point. |
| Incorrect unused draft catalogue | Inspect the recorded digest and every dependent table. The command catalogue --rollback-draft requires the full digest. Any changed node, schema, unit, relationship or dependent record must stop deletion. |
| Binary regression with compatible schema | Quiesce affected producers and consumers. Return the complete component to the preceding certified digests. Preserve populated additions, audit, idempotency records, consumer receipts and the database version. |
| Incompatible persistent change | Keep writes closed and recover a coordinated snapshot into isolation. Compare all external payment facts and subsequent references. Reconcile missing actions under their original keys, then replay from the agreed offsets. Never reissue a collection or release because an acknowledgement was lost. |
| Outbox exception | Reconcile the recipient first. Use the dual-review [repair workflow](../vendor-artisan-staging.md#repairing-delivery-exceptions) for a specific failed event. Compare original event ID, processing receipt and final effect. |

The populated restore [test](../../../services/vendor-artisan-service/tests/integration/restore_test.go) uses a custom dump, a second empty test database and a single-transaction restore. It checks the immutable identity snapshot, seed digest, zero new nodes and exactly one Owner effect. The [Linux job](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/50367736165/job/155386205223) passed through version 95 with matching PostgreSQL 16 client tools. That result covers a disposable database. Coordinated host recovery and actual deployment remain external.
