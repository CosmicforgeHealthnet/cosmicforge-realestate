# Load and security report

An engineering measurement on one shared container (4 cores, 15 GB), with PostgreSQL,
the service, the load and one process test suite on the same machine. It is not a forecast and not a service
level.

## Load

`TestPS32ScaleRecoveryAndConsistency` builds a practice with 10,000 assignments and
100,000 evidence and report records, and runs the profile of the specification. The
numbers below were measured at commit `bb00251`; the test repeats them and fails above
its limits. The limits hold for the program as it is built; under the race detector,
which slows it many times over, the same run checks correctness only.

| Measurement | Result | Aim in the specification |
|---|---|---|
| 100 readers, 1,920 requests | p50 20 ms, p95 33 ms, p99 73 ms, about 4,200 a second | p95 below 500 ms |
| Lists of the large practice | p95 64 ms | p95 below 500 ms |
| 25 writers | p50 48 ms, p95 68 ms, p99 72 ms | p95 below 1.5 s |
| Portfolio batch of 1,000 rows | accepted in 72 ms; two workers assigned all rows in 8.0 s | no row lost or doubled |
| Memory | heap 16 MiB before, 9 MiB after; 8 database connections | no growth |

On the smaller GitHub machine, at staging commit `229c981`, the same run gave p95 83 ms
for readers, 133 ms for the large practice and 186 ms for writers, and two workers
assigned the 1,000 rows in 18.3 s. All limits held.

The same test starts two workers, stops one in the middle of its work, repeats
commands and counts the effects: no double booking, award, signature, charge or
assignment, and no read of another practice's records.

**Not measured:** several machines, a network between service and database, real files,
a week of growth, and live providers.

## Security

| Check | Result |
|---|---|
| Wrong issuer, audience, caller, actor or workspace | Refused; `TestPSSECActorAndServiceBoundary` and the gateway tests |
| Property, sale and project named by a client | Proved at the owner of the record. An earlier version forwarded them unproved; found by the PS-J48 journey and repaired in `0e4cc0f` |
| Records of another firm, client, institution or bidder | "Not found" in every area's test |
| Signed bytes | The database refuses to change them; the export verifies without the service |
| Callback addresses | Private, local and redirected addresses are refused; certificates are checked |
| Instructions hidden in documents | They reach no tool and change no record; `TestPS26AIConsentAndHumanApproval` |
| Uploaded content | Type is checked by content, not by name; `TestDrawingContentIsChecked` |
| Secrets in logs, events and notices | None; scanned by gitleaks with the rules of the repository |

The threat model is in `THREAT_MODEL.md`.

**Residual risks.** Access tokens are bearer tokens for 15 minutes, checked against
the session on each request here. A person who may open a file can still photograph
it; a watermark and the access history show who did. No outside penetration test was
made.
