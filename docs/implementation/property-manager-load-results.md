# Property Manager — load test results (spec §26, S26-03)

Measured by `TestLoadDirectoryQuoteDashboardAndLastCapacity` (`services/property-manager-service/tests/integration/load_test.go`). Each run is a single property-manager-service in-process HTTP server against real PostgreSQL 16, with signed service calls for the owner. The data is seeded through the real APIs: 25 verified, published managers with packages, price books, capacity and service areas, and 60 live owner mandates for one manager. Latency covers the handler and the database, not the gateway or the network. These figures are measurements from one developer machine (Windows, 2026-12-03). They are not capacity claims. The test fails if any scenario's p95 exceeds 3 s or if capacity is oversold.

| Scenario | Requests | Concurrency | p50 | p95 | Max | Result |
|---|---|---|---|---|---|---|
| Directory search, region and service filters, 20 per page | 200 | 1 | 13.3 ms | 15.2 ms | 80.9 ms | all 200 |
| Directory search, region plus remaining-capacity filter | 200 | 20 | 76.2 ms | 155.1 ms | 186.8 ms | all 200 |
| Locked quote for 120 units (published price book, VAT) | 40 | 4 | 7 ms | 17 ms | 17 ms | all 201 |
| Manager dashboard with 60 live mandates | 100 | 10 | 22.3 ms | 38 ms | 41.5 ms | all 200 |
| Last unit of capacity: 39 of 40 held, 20 owners request 1 unit at once | 20 | 20 | n/a | n/a | 34 ms (all) | exactly 1 × 201, 19 × 409 `CAPACITY_EXHAUSTED`; 40 units held |

The last-capacity race is serialised by the row lock on the capacity rule (`firms.Reserve`). A held reservation is never oversold.

Re-run: `cd services/property-manager-service && CF_TEST_POSTGRES_URL=… CF_REQUIRE_INTEGRATION=1 go test ./tests/integration/ -run TestLoadDirectory -v`. CI runs the same test in the Backend workflow on Linux.
