# Property Operations migration runbook

> **Passwordless change.** The current procedure, with the backup that must exist before it and the latest results, is in [Moving the two old databases to one-time codes](passwordless-cutover.md). Dated results below come from before that change.

## Rehearse locally

Use a fresh disposable PostgreSQL instance. The rehearsal scripts reject existing target databases and retain both pinned source histories. The offline checks compare all origin table signatures and command outcomes. The recovery drill tests both writer fences and broker replay. [Rehearsal commands](../../../scripts/operations/property_operations/README.md)

## Prepare a reviewed import

1. Record the full release SHA, exact immutable image digest, mapping revision, both source migration heads, and all three backups' access and restore procedures. Reconcile this record with the [staging review](staging-topology-review.md).
2. Keep the two source backups immutable and recorded separately. Export each within a consistent snapshot with its origin name, migration history, relation inventory, per-table row count and SHA-256, sequence positions, and input digest. Restore both backups to an isolated instance and verify the manifests against the per-column and key catalogue. [Database map](source-to-target-database-map.md)
3. Apply the canonical and both origin histories to a new target. Use independent migration and runtime principals. Verify pool database and search path checks and the absence of public grants before starting a writer. Preserve origin UUIDs, relationships and the original command and event IDs.
4. Import the verified bundles in deterministic table order using the batch journal. Run the same import again on the same target. Match the per-table counts and digests, sequences, foreign keys and both command receipts. Resolve all failed batches and preserve their history before advancing. [Reconciliation evidence](reconciliation-report.md)
5. Validate canonical account and property bindings separately from the byte comparison. Require the exact signed identity, verification and authority readbacks for active links. Record ambiguous accounts and properties in their review queues. Keep their source records and connector references. [Identity policy](identity-linking-and-authz-model.md)
6. Verify existing Payment objects, balances, wallet scope, settled results and unknown or pending references against Payment. Inspect source and target worker delivery, leases and receipts with both origin subjects. Record the queue and offset evidence. [Payment and verification checks](payment-and-verification.md)

An authorized switch requires the exact release evidence, accepted reconciliation and the recovery sign-offs defined in the [handover runbook](cutover-and-rollback.md). The development fixtures use generated data and loopback endpoints.
