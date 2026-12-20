# Property Operations consolidation progress

| Work | Observed evidence |
| --- | --- |
| Source baseline | Staging `12ede77a2df4c784309bd038a1b513e91fbe387f` matched the supplied plan. All five hosted workflows and 46 process tests passed on that revision. Five focused existing Owner and Business tests passed locally against disposable PostgreSQL. |
| Requirements | The evolving register covers 14 workstreams, 46 mandatory journeys, 55 Owner groups, 78 Business groups and 154 Property Manager groups. The separate Provider register retains all 428 requirement groups, 43 journeys and 133 V5 crosswalk entries. |
| Runtime | The candidate builds API, worker and migration entry points from one service module with a single target database. Both origin API handlers, their scoped service identities and all 99 origin migrations are included. The executable readiness rehearsal started both binaries, verified the three origin streams and observed 11 durable consumers. |
| Authority | The focused Go suite passed with six canonical migrations. Verified tests include exact issuer and fresh MFA, quarantined conflict, refresh replay, append-only link evidence, workspace adoption, source property mapping and current verification, revocation and migration downgrade protection. |
| Gateway and Business | Focused gateway tests exercise canonical and legacy actor separation and signed session delegation. The Business PostgreSQL fixture exercised registration replay across aliases, source property access, revoked membership and Manager readback. |
| Migration | Both source chains were restored into 595 origin tables. The populated rehearsal exercised 405 synthetic rows, two interruptions and exact replay. The empty and independently pinned snapshot commands reran with zero outstanding failures or extra canonical effects. |
| Mobile | The Flutter shell passed 41 local tests. A disposable signed gateway also passed Business MFA, company selection, canonical exchange, workspace reads, rotation and logout using synthetic grants. Actual origin detail replay is in progress. |

The [baseline](baseline-and-dependency-audit.md), [requirement register](requirement-regression-matrix.md), [migration results](source-to-target-database-map.md) and [runtime readiness rehearsal](readiness-rehearsal.md) retain the evidence and its scope. The complete counterpart, feature, recovery and release gates are required before retirement of the old runtime entries or final staging certification.
