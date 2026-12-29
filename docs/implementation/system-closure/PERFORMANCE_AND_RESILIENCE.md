# Performance and resilience

These are measurements of single machines. They show that the system stays correct
under pressure and roughly how fast it is there. They are **not** a statement about
production capacity.

## The whole platform at once

`TestPlatformMixedLoadRealProcess`: the gateway and all services with workers, race
detector on, ten databases on one PostgreSQL 16 server, everything on 4 shared CPUs.
Sixteen people of four kinds and anonymous visitors, 32 requests at a time, 15 seconds.
In the middle the Property Operations worker is killed for 5 seconds.

| Request through the gateway | Requests | p50 | p95 | p99 |
|---|---|---|---|---|
| Marketplace search | 1,783 | 61 ms | 120 ms | 153 ms |
| Owner registers a property | 446 | 92 ms | 175 ms | 238 ms |
| Owner's properties | 218 | 79 ms | 138 ms | 176 ms |
| Owner's dashboard | 216 | 127 ms | 231 ms | 288 ms |
| Property manager's cases | 524 | 77 ms | 149 ms | 216 ms |
| Artisan's open repairs | 543 | 73 ms | 149 ms | 201 ms |
| Professional's workspaces | 522 | 75 ms | 139 ms | 220 ms |
| **All, 401 a second** | **6,043** | | | |

No request failed. Each of the 446 writes was sent twice with one key and made 223
properties, all found once across the pages. Every event was delivered after the
worker returned.

## Single services

| Test | Result |
|---|---|
| `TestPS32ScaleRecoveryAndConsistency`, practice of 10,000 assignments and 100,000 records | 100 readers p95 33 ms, 25 writers p95 68 ms; a batch of 1,000 assigned in 8.0 s by two workers, one of which is stopped. GitHub machine: 83 ms, 186 ms, 18.3 s ([report](../professional-services/LOAD_AND_SECURITY_REPORT.md)) |
| `TestLoadDirectoryQuoteDashboardAndLastCapacity`, property managers | Search p95 155 ms at 20 at a time; the last unit goes to 1 of 20 ([report](../property-manager-load-results.md)) |
| `TestMultiSellerCommitments`, last bag of cement | 1 of 100 wins, 99 conflicts, nothing else ([report](../vendor-artisan/load-results.md)) |
| `TestScopedPropertyReadsUnderConcurrentRequests` | 100 signed reads at once in 103 ms ([report](../property-operations-consolidation/security-and-load-results.md)) |
| `TestInternalTransferSmallPoolConcurrencyCompletes` | Transfers finish with only two database connections |

## Failures that were caused on purpose

| Failure | What happens | Test |
|---|---|---|
| Verification, Media or Notification away | An honest refusal; nobody becomes verified; the same command finishes later, once | `TestDependencyOutagesFailClosedRealProcess` |
| Worker killed | Work waits and goes on | `TestPlatformMixedLoadRealProcess`, `TestPMJ22EventResilienceAndWorkerRestartRealProcess` |
| Broker away | Facts and events stay in the database and go out later | `TestJourney09PaymentAndBrokerOutageRecoverWithoutDuplicateEffects` |
| Payment answer lost | "Unknown", read back, never charged twice | `TestOwnerShortletPaymentRefundRealProcess` |
| Redis hangs | Limits continue in each replica after a quarter of a second | `TestStalledRedisKeepsABudgetPerReplica` |
| All databases lost | Restored and compared; work goes on | [DATA_AND_RECOVERY.md](DATA_AND_RECOVERY.md) |
| Shutdown | Running requests finish first | `TestGracefulShutdownWaitsForInflight` |

## Database connections

Load testing showed that the services together can open more connections than
PostgreSQL's default limit of 100. Plan with this, for one replica of each process:

| Service | Pools | Connections at the default settings |
|---|---|---|
| Property Operations | 3 per process (canonical, owner, company), 8 each | 48 |
| Payment | 1 per process, 15 | 30 |
| The eight others | 1 per process, 10 | 160 |
| **Together** | | **238**, and as much again for a second replica |

Use a server per database, or one server with `max_connections` of at least 300, or
lower `DB_MAX_CONNS`. The mixed load above ran with 3 per pool.

## Operations

Every process answers `/health`, `/ready` and `/metrics`, writes structured logs with
the request number, and sends traces when `OTEL_EXPORTER_OTLP_ENDPOINT` is set. Alert
rules exist for Professional Services
(`infrastructure/observability/professional-services.rules.yml`); the counters of the
others need rules when the monitoring system is chosen. Administration shows failed
tasks and messages of every service.

## Not measured

More than one machine, a network between service and database, large real files, weeks
of growth, live providers, and geographic distance. Do this in staging before an
opening date is promised.
