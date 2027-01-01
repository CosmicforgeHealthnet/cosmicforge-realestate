# Performance and resilience, tested again

These are figures of one test machine. They are no promise about real servers.

## Setting

| | |
|---|---|
| Machine | 4 virtual cores (Intel Xeon 2.60 GHz), 15 GB of memory. It also ran the database and the test client |
| Programs | PostgreSQL 16 with its normal settings; one process of each service |
| Places | 100,001 live places in the first table |
| People | 100 customers, each with saved places, saved searches, alerts and transactions. Everyone sends the next request as soon as the last one is answered |
| Command | `CF_LOAD_TARGETS=1 go test ./tests/integration -run 'TestMarketplaceLoad$' -v` in `services/marketplace-service`, with nothing else running, on 1 January 2027 |

## Marketplace with 100,001 places and 100 customers

600 requests each, no error in any line.

| | Seconds | Requests a second | p50 | p95 | p99 | Target p95 |
|---|---:|---:|---:|---:|---:|---:|
| Search, eight kinds | 3.6 | 166 | 590 ms | **1,003 ms** | 1,055 ms | 800 ms, **missed** |
| Dashboard | 2.2 | 268 | 337 ms | 517 ms | 588 ms | 1,500 ms |
| Places like this one | 0.9 | 667 | 139 ms | 190 ms | 208 ms | 800 ms |
| Price history | 0.2 | 2,866 | 32 ms | 54 ms | 58 ms | 800 ms |
| Cost of a place | 0.2 | 3,160 | 29 ms | 44 ms | 53 ms | 800 ms |
| Alerts | 0.4 | 1,622 | 57 ms | 74 ms | 93 ms | 800 ms |
| Saved searches | 0.2 | 3,680 | 26 ms | 40 ms | 47 ms | 800 ms |
| Saved places | 1.7 | 347 | 273 ms | 365 ms | 426 ms | 800 ms |
| Transactions | 2.1 | 292 | 335 ms | 387 ms | 403 ms | 800 ms |
| Activity | 0.1 | 5,164 | 16 ms | 31 ms | 37 ms | 800 ms |
| Own account | 0.1 | 6,159 | 14 ms | 24 ms | 29 ms | 800 ms |
| Saving the same five places | 0.3 | 2,113 | 41 ms | 65 ms | 76 ms | 800 ms |
| Saving searches | 0.2 | 2,434 | 39 ms | 46 ms | 51 ms | 800 ms |

A second run a few minutes earlier gave 952 ms for search. Nothing was saved twice.

### Search misses its target on this machine

The certification of 31 December measured 712 ms. The same code of that day (`2ae375c6`), run again today
on today's machine, also misses the target: 870 ms at 157 requests a second. So the machine is slower
than the one of that day; search itself has not changed since. The two figures of
the current code are 10 to 15 percent above that one run. This is within what we saw between runs, but
we did not prove that it is only chance.

| One search alone | Time |
|---|---:|
| City, features, price order, total order, map area | 6–9 ms |
| Radius | 15 ms |
| With counts | 25–34 ms |
| Three words that a quarter of all places contain | 90–95 ms |

The limit is the processor: the searches read nothing from disk (2.5 million pages from memory),
the Marketplace process used 1.9 seconds of processor time and 8 MiB, and the database the rest. More than half of it goes to
the search for words: it has to weigh all 25,000 matches before it can show the best twenty.
Ways to lower it: a database server of its own; or weighing only the newest matches,
which changes the order that customers see and is therefore a product decision. We changed neither.

## Work of the database and the process

| | Rows read | Pages from memory | From disk | Processor time of Marketplace |
|---|---:|---:|---:|---:|
| Search | 2,773,378 | 2,499,634 | 3 | 1.9 s |
| Dashboard | 863,881 | 551,116 | 57 | 1.4 s |
| Places like this one | 413,507 | 360,322 | 0 | 1.2 s |
| Saved places | 402,555 | 494,409 | 0 | 5.6 s |
| Transactions | 163,962 | 378,457 | 0 | 2.3 s |

Memory of the process stayed below 21 MiB. Saved places costs the process most, because each picture
address is signed for each reader. PostgreSQL reports its counters with a delay; short lines are not exact.

## Through the gateway, with every service

20 customers at once, 200 requests a line, in the construction journey. Ten services, their databases and the
message broker share the four cores.

| | Requests a second | p50 | p95 | p99 |
|---|---:|---:|---:|---:|
| Search for land | 330 | 51 ms | 98 ms | 149 ms |
| Products of vendors | 43 | 452 ms | 668 ms | 732 ms |
| Dashboard | 98 | 152 ms | 559 ms | 664 ms |
| Linked accounts | 194 | 88 ms | 181 ms | 194 ms |
| Alerts | 319 | 51 ms | 114 ms | 141 ms |
| Transactions | 191 | 84 ms | 204 ms | 268 ms |
| Payments | 280 | 61 ms | 121 ms | 135 ms |
| A project | 169 | 105 ms | 176 ms | 205 ms |
| Its budget | 85 | 210 ms | 418 ms | 491 ms |
| Its orders | 72 | 208 ms | 678 ms | 821 ms |
| A refund, read back | 146 | 127 ms | 196 ms | 223 ms |
| A purchase | 306 | 56 ms | 120 ms | 162 ms |
| Its history | 321 | 55 ms | 96 ms | 109 ms |

No request failed. Under the same load nobody received the project, purchase or refund of somebody
else: those requests were all refused.

## Corrected

Places like this one took about 6 seconds with 100,001 places. Three indexes (`00032_similar_places.sql`)
and a search in steps (same type, same city, same region) brought it to the figures above.

## When something fails

| Case | Proof |
|---|---|
| A service behind is away: lists say they are not current, steps answer `503` and nothing happened | `TestMarketTransactionsWithAnOwner`, `TestDependencyOutagesFailClosedRealProcess` |
| The answer of a payment is lost: it is read back, never made twice | `TestCommerceReconcilesLostResponse`, `TestProviderReplayRealProcess` |
| A payment notice never comes | `TestOpenedPageIsAskedAboutWithoutANotice` |
| An event comes twice, late or never | `TestMarketDiscoveryFindsOwnersAndCompanies`, `TestPMJ22EventResilienceAndWorkerRestartRealProcess` |
| A worker stops in the middle of its work | `TestPMJ22EventResilienceAndWorkerRestartRealProcess` |
| Two people want the same room or the last item | `TestCustomerStayRealProcess`, `TestCrossServiceTenantIsolationAndConcurrentInventory` |
| CF Meet is away (labelled double) | `TestVendorAftercareRealProcess` |
| A migration is killed halfway | [36](36-DATABASE-AND-MIGRATION-RETEST.md) |

## Not measured

Long runs over hours, several processes of one service and a broken network between servers need real
servers. They belong to the trial operation on staging ([26](26-STAGING-DEPLOYMENT-RUNBOOK.md)).

## Connections to the database

With the default of ten connections for each process, the whole platform can want more than the 100 that
PostgreSQL allows by default. On `c19e8305` GitHub's PostgreSQL wrote "too many clients already" while
twenty customers read at once, and pages answered `503`. The same happened here on purpose:

| `DB_MAX_CONNS` | Most connections seen | Refused by PostgreSQL | `TestCustomerConstructionRealProcess` |
|---:|---:|---:|---|
| 10 | 103 | 553 | fails |
| 3 | 65 | 0 | passes |

The test now keeps to three, as the other load tests do. No service was changed. A real server needs
`max_connections` of 300 or more, or lower limits: [runbook](../system-closure/DEPLOYMENT_RUNBOOK.md).
The test also counts every wrong answer now; before, it printed how many kinds there were.
