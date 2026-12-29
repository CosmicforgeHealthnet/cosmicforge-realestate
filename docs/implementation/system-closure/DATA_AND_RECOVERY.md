# Data, migrations and recovery

| Database | Current migration | Upgrade from populated older data |
|---|---|---|
| `property_operations_db` canonical / `po_owner` / `po_business` | 00010 / 00043 / 00060 | `TestPropertyOperationsMigrationRoundTripAndPopulatedDownGuard`, `TestPasswordlessMigrationKeepsEveryAccount`, `TestBusinessPasswordlessMigrationKeepsEveryCompany`, `TestAnnexDUpgradeFromPopulatedSchema37` |
| `artisan_db` | 00213 | Provider upgrade suite, `TestProviderDatabaseCatalogue` |
| `professional_services_db` | 00026 | `TestPSMigrationPopulatedUpgrade`, `TestPSMigrationInterruptionAndRestore` |
| `property_manager_db` | 00028 | `TestManagerAccountRecovery` and the module's migration tests |
| `marketplace_db` | 00024 | `TestMigrations` |
| `admin_db` | 00019 | `TestMigrations` |
| `notification_db` | 00018 | `TestMigrationsFromEmptyDatabase` |
| `payment_db` | 00015 | `TestHistoricalRoleWalletMigrationPreservesBalancesAndJournals` |
| `verification_db` | 00006 | `TestMigrationsFromEmptyDatabase` |
| `media_document_db` | 00003 | `TestMigrationsFromEmptyDatabase` |

## Rules

- An applied migration file is never edited; the pipeline checks the hashes.
- A migration runs in its own process before the service starts. A failed one leaves
  the version before it; repair and run it again.
- Identifiers of people, companies, properties and money never change in an upgrade.
- Deleting password hashes cannot be undone. Everything else about the account stays.
- A step back over a migration that holds new records refuses. Go forward with a
  repair, or restore the backup that was taken before.

## References between databases

There are no foreign keys between services. A reference has the source and the number,
is read again before it matters, and an unknown one is refused. Payment journals,
signatures and audit rows are protected by the database itself
(`TestLedgerInvariantsImmutableAndReversal`, `TestLifecycleAllocationImmutabilityAndCorrection`).

## The recovery drill

In `TestProfessionalRemoteOwnerRealProcess`, in the middle of a build:

1. every service and worker is killed at once;
2. all ten databases are saved with `pg_dump`, then dropped;
3. they are restored; the rows of each table are compared by checksum, and the whole
   definition of the schema by text, without the brackets that a restore writes anew;
4. the services start, and the same people finish the build with their old sign-in.

Last run on this machine: 10 databases, 1,372 tables, restored, compared and serving in
16 seconds, with test-sized data. Real data takes longer; measure it in staging.

`TestProviderOriginRecoveryAcrossRestore` and `TestPSMigrationInterruptionAndRestore`
cover a restore with waiting events and an interrupted migration.

## Taking over the two former property databases

Needed only where `individual_owner_db` and `business_operations_db` hold real data.
The [migration runbook](../property-operations-consolidation/migration-runbook.md) and
[cutover guide](../property-operations-consolidation/cutover-and-rollback.md) describe
it, with the change to one-time codes in
[passwordless-cutover.md](../property-operations-consolidation/passwordless-cutover.md).

The Backend workflow rehearses it on PostgreSQL 18 with made-up data on every push:
import, interruption and continuation, exact comparison of accounts, memberships,
properties and money, locked-out former writers, restore, going back, and sign-in by
code with the second factors that people already had. An installation with real data
must pass the same rehearsal with a copy of that data before it switches.
