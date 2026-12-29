# Property Operations handover and recovery

> **Passwordless change.** The current procedure, with the backup that must exist before it and the latest results, is in [Moving the two old databases to one-time codes](passwordless-cutover.md). Dated results below come from before that change.

The [recovery fixture](../../../scripts/operations/property_operations/recovery_fixture.py) is limited to disposable local databases, synthetic application roles and a temporary JetStream server. It cannot change a deployed route, stop an existing service or connect to staging. This document describes the controls a separately authorized release would need.

## Before opening a window

Assign one incident lead, one release operator, an independent database reviewer and owners for Gateway, identity, delivery and financial reconciliation. Record the approved window, candidate and previous immutable image digests, configuration checksums, trusted issuer and service audiences, routing map, migration versions and backup custody. Require tested restore access before the freeze. Never put tokens, passwords or source rows in the release log.

1. Inventory each writer, including API replicas, scheduled jobs, consumers, maintenance processes, externally triggered callbacks and automation accounts. Record database and broker privileges, active leases, next retry times, idempotency scopes, producer names, durable names, last acknowledged sequences and outstanding payment, ownership and verification decisions.
2. Pause new mutations at the gateway and signed internal paths. Stop writers and consumers and drain open transactions. Durably retain accepted callbacks and pre-existing queues under their original IDs. Stop sequence allocation. A request accepted by another service retains its original receipt and provider reference.
3. Fence old database writers and broker publishers. Existing sessions, inherited role privileges, owner privileges and automatic restarts must all be covered. Test a read and a denied write as every former writer. A failed denial, unresolved prepared transaction or unaccounted producer blocks handover.
4. Capture final read-only source backups and manifests from the same frozen boundary. Compare them to the last rehearsal and include every delta. Restore-test both backups. Import into the fenced candidate using the [database map](source-to-target-database-map.md). Keep original encrypted credentials, audit evidence, leases, event IDs, idempotency keys and stored responses. Require exact table, ancestry, financial group and relationship checks, no unaccounted records, and explicit handling of all reviews and rejected batches.
5. Verify the canonical registry and review queues. No conflicting account or property is linked from a matching email, UUID, title or address alone. Validate credential revocation, source checks, legal-party scope, workspace selection, delegated grants and payment status readbacks. Verify broker permissions and absence of duplicate publishers before enabling the candidate.

## Switching the writer

Treat the verified, sealed import as the baseline. An auditable first-write boundary starts **before** the candidate can accept a command, renew a lease, change delivery state or issue an external effect. Keep old writers fenced. Install the candidate public and internal routes, issuer aliases, callback ownership and broker permissions under the same change barrier. Enable only the new writer and its designated consumers. Record the instant of first accepted mutation and stop if that instant cannot be determined.

Smoke-test both legacy aliases and the new account and property paths with approved fixture users. Check idempotent retries, session revocation and authority denial. Monitor outbox and callback backlog, old durable positions, permission failures, duplicates, lease expiry, financial mismatches and unrecognized authority references. Verify that only genuinely unpublished work was delivered and that historical events were not republished. Keep both old databases read-only and recoverable.

| Observed state | Permitted action |
|---|---|
| Candidate sealed, old writers frozen, no target mutation or external effect | Fence the candidate first, confirm its write boundary remains clean and recompare the old frozen manifests. Restore previous routing, issuer configuration and broker ownership while writes are still blocked. Only then enable the former writers. |
| First target write, accepted external effect or uncertain boundary | Block any simple rollback. Freeze intake and both sets of writers. Preserve the latest target, command receipts, delivery state, upstream acknowledgements and both source backups. Escalate to the incident lead and financial and ownership reviewers. |
| Recovery after a write | Restore the latest accepted state into isolation. Reconcile command keys, replies, provider references, events and monetary and title changes against the journal and authority readbacks. Use a reviewed forward repair or a separately verified lossless reverse/replay. Re-enable exactly one writer only after an independent sign-off. |

## Disposable drill

With the [local prerequisites](../../../scripts/operations/property_operations/README.md), run

```powershell
python -X utf8 scripts/operations/property_operations/recovery_fixture.py --pg-bin "C:\Program Files\PostgreSQL\18\bin"
```

This drill uses independent source writers and a candidate writer. An explicit DML probe checks the source privilege fence. Transactional [test triggers](../../../scripts/operations/property_operations/fence.sql) guard the candidate application tables. A rollback of a transaction leaves the clean marker intact. The first committed row mutation dirties it in the same commit, including worker changes. The test marker serializes writes for observation and is specific to this disposable drill.

The worker publishes a pending synthetic event to each original namespace. A read-only broker observer checks the envelope, subject, producer, payload and `Nats-Msg-Id`. Both origins deliberately reuse event UUID `01900000-0000-7000-8000-000000000024`. The test stops the broker, checks that the worker loses readiness, and records a second synthetic command and outbox event ending in `0025` during the outage. After restarting the same broker store, it checks acknowledgements and exact stream counts. A successful drill must reject rollback, fence both writers and restore the latest target with the original pending and completed receipts and the post-handover command intact.

These controls exercise a database privilege boundary and recorded delivery behavior. A live window additionally requires an externally coordinated intake and publisher fence and verified recovery of every external effect. No live cutover or reverse migration is authorized here.

## Recorded synthetic recovery result

The local Windows run started at 2026-12-20T05:01:59.1170559+01:00. The report was captured after exit at 2026-12-20T04:03:51.6675437Z. It used the fixture's `run` and `binaries` entry points with `isolated(port=55492)`, PostgreSQL 18.4, the real Go worker and a private NATS Server v2.15.0. Exit code 0 confirmed the following checks.

| Check | Result |
|---|---|
| Before import | Both independently authenticated source writers received SQLSTATE 42501 when attempting to update an existing receipt. |
| Preserved input | Owner 41 had 56 rows, Business 58 had 351. The extra unpublished probe in each source accounts for the two-row difference from the 405-row baseline. Both schema digests matched the reviewed inventory. |
| Target import | Canonical 00006 applied. The journal reconciled 407 rows, 16 committed batches and two resolved injected failures. No batch was recopied on replay. The restored target retained two aggregate receipts, four quarantined account candidates and two property records with the same original ID. |
| Before the first commit | A rolled-back target transaction left the marker clean. Both candidate origin writes were rejected after fencing. Frozen source digests matched before reopening old writers and again after re-freezing them. |
| Restart | Each origin stream contained exactly one event before the stop and two after restart. The exact UUIDs `01900000-0000-7000-8000-000000000024` and `01900000-0000-7000-8000-000000000025` matched both the envelope and JetStream message header in each producer's stream. The worker returned 503 during the outage, then regained readiness. |
| After a committed write | The rollback compare-and-set was refused during the outage and after recovery. Old and candidate writers were denied. A fresh restore retained the dirty, stopped fence, original command replies and pending receipts, prior processed-event records, untouched published and leased rows, and both acknowledged deliveries per origin. Each new synthetic `cutover-command` retained its own response bytes and 201 status. |

The decisive output lines were

```text
Both source writers blocked by SQLSTATE 42501 before capture
Clean rollback, source re-freeze and handover verified
JetStream restart verified original and outage IDs in each stream
Blocked rollback after a target write. Both writers fenced. Latest target restore matched.
```

The two local inputs had LF-normalized SHA-256 values `99a4b0d1e50514f5f438c52966737e49a5f582c570025da949b2827e55b71627` for `recovery_fixture.py` and `75dceeb8541c0edec1950859be0bf28b60b4bcc0b52652412f3b85162a7dbd69` for `fence.sql`. This was a local integration result recorded during candidate development. A final release needs evidence bound to its exact revision.


## Outbox lease checks on 20 December 2026

The extended fixture passed on Windows from 11:28:10 to 11:29:44 CET using the command above. It created a fresh local PostgreSQL 18 cluster on a random loopback port and a private JetStream server. The 407-row import again reconciled 16 batches, recovered both injected failures and copied zero batches on replay.

1. Before freezing, both original application roles could claim only the due event ending in `0024`. Each could extend and acknowledge the active `frozen-worker` lease ending in `0020`. The probes rolled back every successful statement.
2. After freezing and while the candidate was active, both old roles received SQLSTATE `42501` for each claim, extension and acknowledgement attempt. The candidate could claim only the due event. That rolled-back claim left the clean rollback point available. Fencing the candidate then denied its next claim.
3. The actual candidate worker delivered `0024` and recovered `0025` after the broker outage. The committed target change blocked clean rollback. For each origin, the complete `0020` row matched its pre-freeze snapshot in the frozen source, stopped target and restored target. The original lease stayed live with its owner, expiry and attempt count unchanged.

This checks SQL privileges, lease selection and real broker replay on synthetic data. The lease-extension attempt is a direct SQL probe. It does not simulate a running legacy publisher or a production broker credential handoff.

The LF-normalized fixture SHA-256 was `275481e3f689aaa594510274ca7a6a6d79113f84e893acb4089f872dc8b34a49`. The fence SQL retained its earlier hash. The local redacted output `worker-lease-handover.log` had SHA-256 `46247C146F78BA16A3F23EDBABD7C12BDCBF6AFAA61B74F78B4116EB15F77C2E`.

## Recovery with the retained Business permissions

The final local PostgreSQL 18 drill restored 409 rows across 16 batches, recovered both injected interruptions and replayed zero batches. The restricted target worker preserved the original leases and recovered both JetStream streams after restart. Once a target write committed, the drill fenced both writers and recovered from the latest target snapshot. Canonical migration 7 and all 99 origin migrations were present. The raw local rehearsal log had SHA-256 `cc5ca5679f121d69149c5149028c51729cd19c516cf2c43ccf44133030cb0866`.

## Migration 00009

Canonical sign-in needs migration 00009. Stop the previous API before it is applied: that version writes session bindings against a key which the migration replaces, so linking would fail until the new version runs. Existing sessions and bindings stay valid. Going back to schema 8 is refused while sessions opened by canonical sign-in exist. End those sessions and use a reviewed forward repair rather than deleting the records.
