# Performance and resilience

Measured on 31 December 2026. The retest of January 2027, with more operations and on a slower machine,
where search missed its target, is in [35](35-PERFORMANCE-AND-RESILIENCE-RETEST.md).

## Measured

`TestMarketplaceLoad`: one Marketplace process and one PostgreSQL 16 on a shared machine with
four cores that also ran the test client; 100,001 live places; 100 customers who each send the
next request as soon as the last one is answered; 600 requests each. Third parties are not part
of it.

| | Requests a second | p50 | p95 | p99 | Errors | Target p95 |
|---|---|---|---|---|---|---|
| Search, eight kinds: city, features, words, price order, total order, map area, radius, counts | 205 | 458 ms | 712 ms | 832 ms | 0 | 800 ms |
| Dashboard | 1,449 | 51 ms | 153 ms | 168 ms | 0 | 1.5 s |

One search alone takes 3–11 ms, 31 ms with counts and about 140 ms for words that a quarter of
all places contain. Before the change of 31 December the same load gave a p95 of 3.4 s; the
order is now stored and indexed (`00031_search_order.sql`).

Run it with `CF_LOAD_TARGETS=1 go test ./tests/integration -run TestMarketplaceLoad -v` on a
quiet machine; then the targets must hold. The pipeline shares its machine and only checks that
no request fails and none stands still. Figures of the real servers are open until there is one.

## When something fails

| Case | Behaviour | Proof |
|---|---|---|
| Property Operations is away | Lists open with `current: false`; steps answer `503` and nothing happened | `TestMarketTransactionsWithAnOwner` |
| The evidence fails after a record was made | The next attempt continues with the same record | `TestMarketRentalApplicationIsDraftedAndSubmittedOnce` |
| An event is lost or comes twice | Records are read again; older statements never win | `TestMarketDiscoveryFindsOwnersAndCompanies` |
| The payment notice is lost | The provider is asked about opened pages | `TestOpenedPageIsAskedAboutWithoutANotice` |
| The handover of a property stops halfway | It continues or becomes `CONFLICT` with an alert | process journey, scenario D |
| Notifications are away | Alerts stay in the application and are handed over later | `TestMarketSavedSearchAlertsAndComparisons` |
| Partner is not connected | The request is refused, never accepted by pretence | `TestCustomerAsksForFinance` |

## Watched

Seventeen alerts belong to the customer side: account links (4), customer cases, urgent reports,
stale records, closures, partner requests, rewards, property reviews, claims, claim notices,
buildings not recorded, stuck payments, access to places and late remedies. The rules and what to
do are in `infrastructure/monitoring/rules/platform.yml`; `promtool` tests them in the Contracts
workflow.
