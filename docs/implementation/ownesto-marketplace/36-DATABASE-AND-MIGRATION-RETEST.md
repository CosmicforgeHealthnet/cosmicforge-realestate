# Databases and migrations, tested again

Each service has its own PostgreSQL 16 database. Only disposable databases were used.

## What changed

Two migrations are new. `services/marketplace-service/migrations/00032_similar_places.sql` adds three
indexes, no column, no row. `services/property-operations-service/migrations/00017_occupancy_changes.sql`
adds one table for changes of who lives in a rented place. Professional Services went from 29 to 30 with the work of others
since the last certification. The tables of all services: [19](19-DATABASE-AND-MIGRATIONS.md).

## The retest

`python3 scripts/testing/migrations.py <old binaries> <new binaries> <address> <dumps>`. The dumps are the
databases that `TestCustomerConstructionRealProcess` left behind when it ran on the last
certification `2ae375c6`: accounts, places, a purchase, a project, payments, documents.

| Database | Version | Rows before | Indexes | Foreign keys | Result |
|---|---|---|---|---|---|
| admin | 19 → 19 | 141 | 77 | 52 | passed |
| artisan | 215 → 215 | 3,102 | 897 | 662 | passed |
| marketplace | 31 → 32 | 147 | 245 | 106 | passed |
| media-document | 4 → 4 | 352 | 36 | 10 | passed |
| notification | 22 → 22 | 563 | 30 | 6 | passed |
| payment | 16 → 16 | 112 | 153 | 130 | passed |
| professional-services | 29 → 30 | 199 | 418 | 320 | passed |
| property-manager | 34 → 34 | 46 | 231 | 147 | passed |
| property-operations | 16 → 17 | 692 (rental journey) | 2,066 | 1,844 | passed |
| verification | 8 → 8 | 240 | 62 | 25 | passed |

For each of them:

1. An empty database takes all migrations. No index is invalid, no constraint is unchecked.
2. The filled database of the last certification is upgraded. The content of every table is
   compared before and after: no row changed or went missing.
3. The upgraded and the new database have the same structure.
4. A second run changes nothing.
5. The migration program is killed again and again while it works; started anew it finishes, with the same
   structure and the same rows.
6. A backup is restored into a new database: same rows, same structure. Its checksum is recorded.
7. The way back and forward again keeps every row. A migration that would delete rows refuses to go
   back; then the way is forward, or the backup.

The marketplace database was also upgraded with the data of the rental and the hotel journey.

In the Backend workflow the migration tests of each service go up, down and up again on every push, and
the job *Property Operations migration rehearsal* practises the import of the old owner and
company databases with interruption, recovery and way back.

## Indexes

The searches of customers were measured at 100,001 places ([35](35-PERFORMANCE-AND-RESILIENCE-RETEST.md)).
Some foreign keys have no index of their own, most of them in the origins of Property Operations
(approvers, earlier versions). That costs time when the parent row is deleted, which the services
do not do in daily work. Nothing was added for them.
