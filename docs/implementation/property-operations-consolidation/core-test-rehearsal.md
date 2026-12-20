# Property Operations core test rehearsal

The full Property Operations Go module completed successfully against disposable PostgreSQL 18.4 on Windows with Go 1.26.12. The run covered 36 test-bearing packages and 134 passing top-level tests. The output contained no failed or skipped tests. The standard fixture-only build tags and hosted race jobs have their own acceptance gates.

| Invariant | Outcome |
| --- | --- |
| Source-backed Business membership | A verified representative adopted the workspace. An active staff member could join that exact organisation after adoption. Staff remained separate from title authority and lost workspace access on suspension. |
| Verified property import | 100 simultaneous Business property adoptions resolved to one canonical property and one append-only audit event in 192.6199 ms. Expired title evidence blocked the verified origin view. |
| Concurrent isolation | 100 simultaneous signed HTTP reads split between an allowed property and a denied foreign property. Every request returned its expected status. The requests completed in 102.8542 ms. |
| Origin identity | Current MFA, source issuer distinction, quarantine, explicit linking, refresh rotation, replay denial and original-session revocation passed. |
| Migrations and preserved contracts | The canonical migration chain round-tripped on an empty database. Populated authority blocked rollback. The original Owner contract and Postman tests passed from the ported package. |

The initial full run found three Owner contract tests still using paths relative to their previous module location. The fixture paths were corrected and the entire module was rerun. The passing log captured at 2026-12-20T04:43:51Z has SHA-256 `b5659a461bb826205b2097bdc11b5616cb100f8563f12f52927ed670a9de32a0`. It reflects the local candidate worktree before final staging certification.

A subsequent run passed the signed `TestCanonicalMaintenanceOriginFixture` and all five `TestPropertyMaintenanceReadScope` subtests in 0.627 seconds for the package. Six focused authority integrations passed in 17.491 seconds. The 100-request samples took 116.6452 ms for isolated reads and 192.9207 ms for property adoption. The latter again committed one canonical property and one audit event. The signed fixture also denied a mismatched Verification authority and ambiguous or reassigned origin aliases. [Canonical API handoff](candidate-api-handoff.md)
