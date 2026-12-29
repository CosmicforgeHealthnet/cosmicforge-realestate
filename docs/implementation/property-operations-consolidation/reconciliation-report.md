# Data reconciliation results

> **Passwordless change.** The current procedure, with the backup that must exist before it and the latest results, is in [Moving the two old databases to one-time codes](passwordless-cutover.md). Dated results below come from before that change.

| Disposable run | Result |
| --- | --- |
| Empty independent source databases | Both originally pinned migration heads restored and compared. The importer recorded a repeatable empty result without creating canonical grants or duplicating effects. |
| Populated snapshots | 595 origin tables, including 51 relation names found in both origins and resolved by origin namespace. The source-to-target checks reconciled 405 synthetic rows. Two injected interruptions resumed by verified batch state. |
| Repeat of pinned snapshot inputs | Table and history manifests matched, and completed batches did not copy again. Legacy qualified property and account references remained associated with their issuing origins. |
| Recovery drill | Reconciled 407 rows, including two extra unpublished event probes. Sixteen committed batches, two recovered interruptions, two retained aggregate receipts, four quarantined account candidates and two property records with the same original ID. |
| Writer and delivery recovery | Both original writers were fenced with SQLSTATE 42501. A pre-write reverse restored the source snapshot digests. A committed target write prevented simple reverse. After recovery, the original and new event UUIDs matched the envelope and JetStream message header in both origin streams. |

Every row above came from generated test records. There has been no migration, readback or reconciliation of staging or customer records. Use the reviewed commands and detailed fixture assertions to reproduce and inspect the results. [Database catalogue and snapshot results](source-to-target-database-map.md) · [Recovery drill](cutover-and-rollback.md)
