# Property Operations database map and recovery rehearsal

The starting point is staging `12ede77a2df4c784309bd038a1b513e91fbe387f`. [ADR-0015](../../adr/0015-property-operations-consolidation.md) assigns canonical authority to `property_operations`. This [machine-readable map](source-database-catalogue.v1.jsonl) is the field-by-field PO-02 preservation contract for the two private namespaces. The [offline rehearsal](../../../scripts/operations/property_operations/offline.py) exercises the PO-11 preservation and recovery path with isolated PostgreSQL 18 databases. The archived [Owner](../../../archive/individual-owner-service/) and [Business](../../../archive/business-operations-service/) modules supply the original migrations and sqlc files. The rehearsal runs both with `GOWORK=off` outside the active workspace. Their module identities, event producers and source hashes remain unchanged.

## Inventory

| Source | Owner | Business |
|---|---:|---:|
| Original database | `individual_owner_db` | `business_operations_db` |
| Destination schema | `po_owner` | `po_business` |
| Contiguous Goose versions | 1–41 | 1–58 |
| Tables including Goose history | 166 | 429 |
| Ordinary table columns | 2,176 | 6,445 |
| Primary keys | 166 | 429 |
| Foreign keys | 311 | 1,448 |
| Unique constraints | 56 | 594 |
| Check constraints | 786 | 2,768 |
| Exclusion constraints | 1 | 0 |
| Indexes | 438 | 1,368 |
| User triggers | 57 | 454 |
| Application functions | 13 | 90 |
| Sequences | 1 | 3 |
| Views | 1 | 0 |
| sqlc configuration, inputs and generated Go files | 43 | 19 |

Each JSON line records a header, origin, migration checksum, sqlc file checksum or PostgreSQL object. Each object has an explicit destination. Its columns, constraints, indexes, predicates, trigger functions, sequences, ownership dependencies and view definitions move intact. `@local` denotes the source's own namespace. PostgreSQL formats CHECK expressions to preserve their logical meaning across dump and restore, which may reassociate AND terms. Source file digests use UTF-8 with LF endings. There are no application enum or domain types or partitioned tables in these chains. Owner uses `btree_gist` version 1.8, the `property_access` view and a Goose sequence. Business has its own Goose sequence and two ordered history sequences.

The catalogue header identifies 51 overlapping table names. Identical names and even identical identifiers remain distinct by origin. Every source table retains its original primary key, column names, data types, default expressions, checks, relationships and row bytes under PostgreSQL text COPY. Baseline changes require a regenerated and reviewed map, fresh pinned data and a new rehearsal. A new unsupported relation layout fails capture.

| Source family | Preservation rule and future authority |
|---|---|
| Owner accounts, Business accounts, credentials, MFA, sessions, challenges and lockouts | Keep encrypted bytes and key references with the source verifier. `po_import.account_refs(origin, source_account_id, state)` exposes only qualified IDs and review state. A reused ID or an incompatible account ID is quarantined. Other candidates, also two accounts with the same email address, remain unlinked. Proving both identities and consent is a separate canonical operation. |
| Owner properties and units | Keep title, co-owner evidence and the parent-unit tree. The personal source scope is the owning account. |
| Business inventory, properties, organisations, branches and approvals | Keep organisation scope and typed anchors, physical containment and separate operating relationships. Do not equate an employee with a legal party. |
| Property aliases | `po_import.property_refs(origin, source_property_id, source_workspace_id, state, shared_source_id)` carries the personal account or corporate organisation as source scope. An ID reused by both origins sets a diagnostic flag on each qualified reference. Both records retain their own source scope. A missing scope is invalid. The signed canonical import still requires verified source title and workspace authority before issuing a property link or grant. |
| Leases, bookings, work, commerce, tax, insurance, collections and project contracts | Keep qualified source references and history with their existing legal owners. No rewrite of externally observed identifiers, amount, currency, ledger references, policy versions, signed approval terms or provider evidence. Payment retains funds authority. |
| Audit, outbox, processed events, command receipts and migration history | Each origin retains the full row including previous producer, subject, aggregate, locks, attempt counts, response body and publication state. Consumers remain stopped. No import event is published and no leased command is executed. New dispatch requires fenced ownership and reconciliation with the external authority. |

## Run the offline tool

Use Python 3.10+, the repository's Go toolchain and dependencies, PostgreSQL 18 client and server binaries and `btree_gist`. Run as an unprivileged OS user with local temporary storage for two sources, restore tests, COPY files, the target and a recovery copy. Put the PostgreSQL 18 binary directory on PATH or pass `--pg-bin`. The process starts a fresh SCRAM-protected cluster on an unused loopback port with 24 MB shared buffers and 24 connections. It ignores inherited PostgreSQL connection settings, runs each original migration command serially and stops the temporary cluster on exit. No deployed connection, broker or external provider is used.

```powershell
python -m unittest discover -s scripts/operations/property_operations -v
python scripts/operations/property_operations/offline.py check
python scripts/operations/property_operations/offline.py rehearse --empty
python scripts/operations/property_operations/offline.py rehearse
```

`check` compares the regenerated schema to the committed JSONL. `catalogue` rewrites it for deliberate review. `--empty` retains Goose rows and migration seeds. By default the rehearsal adds deliberately conflicting accounts, properties, unit ancestry, encrypted binary samples, financial terms, audit history, published and leased events, consumed events and pending and completed commands.

To separate export and import, run `rehearse --save <new-private-directory>` on synthetic sources. Take the emitted SHA-256 through a separate trusted channel. Run `rehearse --snapshot <directory> --sha256 <pinned-digest>` in a fresh process. The loader only accepts a v1 data-only bundle containing `snapshot.v1.json` and `OWNER` and `BUSINESS` directories, each with a matching text COPY file for every table. It rejects missing and extra files, mismatched versions, changed counts, changed digests and invalid sequence states. DDL always comes from the independently migrated local source chains. The digest checks integrity and requires an independently trusted pin. It cannot confer authorization.

For separately authorized frozen extracts, require matching PostgreSQL 18 schema and source history, a dedicated read-only export identity, all writers and sequence allocators frozen, encrypted storage and an approved custody record. Use the same sorted text COPY, UTC, ISO YMD dates, PostgreSQL intervals and hexadecimal bytea encoding as [snapshot.py](../../../scripts/operations/property_operations/snapshot.py). Capture exact sequence values including `is_called`, financial summaries and graph counts. Keep source archives, COPY files and pins out of version control. The CLI has no facility to connect to a running source or accept a third-party executable archive.

## Validation and recovery controls

1. Rebuild the two clean databases through their real Goose commands and compare every applied version, object and reviewed file. Freeze writes before the first data capture. Use a repeatable, read-only snapshot. Measure exact row counts and SHA-256 per sorted table, including zero-row tables, plus every sequence's value and call state.
2. Take a private custom-format backup of each isolated donor. Restore it into a fresh scratch database and compare the schema, history, content and aggregates. Rename only that scratch schema. Generate pre-data and post-data from this local restore. Revoke PUBLIC privileges and keep workers and normal service roles out during import. Each Goose journal keeps its complete original rows and sequence.
3. Create `po_import` separately. Apply pre-data, then copy batches of at most 5,000 rows and 40 files. Each transaction commits its receipt and rows together. The origin binds a digest of its chain, schema, files and sequence metadata. A changed input, missing sealed receipt or changed batch digest stops the run. A failed batch is retained in the pinned input and identified by origin, batch and SQLSTATE. Resolve the cause and retry that exact snapshot. Corrections to the snapshot itself need a new rehearsal. Do not edit committed receipt hashes.
4. The built-in failure exercise raises SQLSTATE 22012 after a nonempty COPY and a previous committed batch. It verifies the failure record and missing receipt, resumes and repeats the whole load. Replaying a sealed origin must copy zero batches. This interruption is exercised within one sandbox, which the command discards on exit. A lost sandbox requires rebuilding from the same frozen inputs.
5. Apply exact sequence state and post-data. PostgreSQL rebuilds indexes and validates foreign keys and exclusion constraints. A failed seal can repeat the sequence assignment safely while allocators stay frozen. Compare all table counts and content digests again. [Aggregate checks](../../../scripts/operations/property_operations/checks.py) compare each populated minor-unit field by source party, currency, table and field. They preserve gross, paid and other components separately. Missing parties and uncertain currencies block verification. Ancestry checks reject cycles and cross-scope parent edges and compare direct and transitive relationship counts. The complete rows independently cover all other relationships, JSON projections and external references.
6. Reconcile the private account and property reference views, command states and journal totals. Dump the combined target to a fresh local backup, restore it into a different database, then repeat origin checks and journal and reference counts. The process reports counts only. Approval of a new source link, ownership claim, grant, payment or retry remains outside this rehearsal.

## Release and rollback boundaries

A staging operator needs a separately approved window, independent offline credentials and encrypted, restore-tested backups. Freeze both API writers, schedulers, consumers, external callbacks and sequence allocation. Drain or preserve unfinished work with its original receipt and lease. Record confirmed external effects and outstanding status reads. Reconcile a fresh final frozen snapshot after any change. An earlier rehearsal cannot serve as the final delta.

Keep one writer for each obligation. Before enabling writes, compare mappings, review dispositions, legal and monetary evidence, grant scopes, pending commands and delivery positions. Switch gateway and signed internal aliases, issuer trust, callback ownership and consumer leases under the same fence. Start workers only after their predecessors have stopped. Monitor duplicate receipts, backlog, outbox leases, source-qualified authorization, settlement discrepancies and recovery alarms.

Before the first target write, verify the frozen sources, disable the candidate, restore the previous routes and consumer assignments and release the old fence. After any accepted target write, preserve the target journal, stop competing writers and use a verified reverse/replay or forward-recovery procedure. Escalate unresolved effects before allowing another writer. Keep read-only source backups. The rehearsal never changes live routing or services.

## Reproduction on the combined target

The default rehearsal starts with an empty `property_operations_db`, loads the preserved origin schemas and runs the unified migration command against the two imported Goose journals. The latest tested canonical head for both seed-only and pinned bundle import is 00006. Restoring the combined database must prove both imported histories and their contents unchanged. Its `public` migration and delivery records are independent of both source copies. After comparing both imports, [publish_refs.sql](../../../scripts/operations/property_operations/publish_refs.sql) records eligible UUIDv7 references in `property_operations.account_origins` with no canonical account or evidence. The review views retain incompatible IDs privately. No synthetic grants, parties, property links, sessions or workspaces are issued. The transactional receipt includes only origin, source digest, batch and row counts. Repetition must preserve exactly one audit row per origin, every unresolved state and an empty canonical outbox.

For isolated API fixtures that only need the migrated baseline, [fixtures.py](../../../scripts/operations/property_operations/fixtures.py) supplies `seeded_database(db)`. This fast path runs the unified migrator from empty and verifies all three applied histories. It skips the failure injection, content and audit checks of the full rehearsal. It needs no placeholder accounts or test roles. Use a fresh cluster per fixture and inherit the temporary connection environment only for that child process.

```powershell
Push-Location scripts/operations/property_operations
@'
from fixtures import seeded_database
from sandbox import isolated
with isolated() as db:
    database = seeded_database(db)
    print(database)
'@ | python -X utf8 -
Pop-Location
```

The `with` block bounds the cluster lifetime. Inside it, use the generated loopback port and the returned database name. Bind an origin-specific search path only for a trusted module whose caller has already been authorized for that origin. Keep migration credentials out of runtime service configuration. The eventual service uses restricted runtime roles and explicitly scoped access. The disposable cluster uses its own temporary migration identity.

## Local verification

PostgreSQL 18.4 on a private Windows loopback cluster ran the Owner 00041 and Business 00058 chains serially. The default populated rehearsal included canonical 00004, compared both donor backups and the combined restored backup and replayed the import without recopying rows. The synthetic rows deliberately reuse UUIDs and event IDs across the two sources. The two event leases, two pending commands, two processed and two published events survived. Five financial groups and two physical edges reconciled. The negative session probe found no session from missing proof. These are isolated synthetic data checks. Authoritative customer matching, production reconciliation, external effects and live failover remain outside this evidence.

A second pair of runs used the integrated migration command through canonical 00006. The seed-only check retained 42 Owner and 329 Business rows, including the two Goose histories. The separate pinned v1 snapshot restored 55 Owner and 350 Business rows. The synthetic manifest digest was `1dec437320b25495ea6e185391ee58de3d45e7e844f26e86341428cb593959a8`. A freshly generated fixture contains new timestamps and therefore needs its own pin. Both runs committed 16 batches, replayed zero batches and yielded two aggregate audit receipts. Alias mismatches, outstanding failures and unintended effects were zero.

The five tests in [test_offline.py](../../../scripts/operations/property_operations/test_offline.py) cover round trips, version and content drift, missing and extra files, invalid sequence values, unsafe record boundaries and bounded row splitting.
