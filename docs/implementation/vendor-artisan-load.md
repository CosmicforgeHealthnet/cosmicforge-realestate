# Provider contention and recovery checks

## December 19 local run through Provider migration 186

A separate race-enabled run used one Go scheduler thread on the same Windows machine and PostgreSQL 18. Each of 100 distinct buyers reviewed a separate quote for the same machine and interval. The test read the winning buyer and reservation from the database, then checked that the equipment no longer appeared as available. The Vendor pause scenario released the pending proof responses after at least eight requests reached the upstream service. All 100 commands were denied and there were no stock movements.

| Test | Requests | Winners | Conflicts | Elapsed | Requests/s | Median | p95 | Maximum |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| TestRentalReservationContention | 100 | 1 | 99 | 2.906 s | 34.41 | 2.791 s | 2.832 s | 2.841 s |
| TestMultiSellerCommitments | 100 | 1 | 99 | 3.211 s | 31.15 | 2.717 s | 2.791 s | 3.119 s |

The five-test run also covered managed refunds, appointment handling and staff access. It passed in 81.939 seconds. These timings include concurrent local builds and a second process suite. See the [CI measurements](vendor-artisan/load-results.md) for the staging runner.

## Earlier measurements through migration 91

These are local, race-instrumented correctness tests on 18 December 2026 using a working tree based on 55ad51e with Provider migrations through 91. They are independent of final staging CI.

The machine ran Windows amd64 on an Intel Core i7-11370H with 8 logical processors and about 16 GiB RAM. Go 1.26.12 ran with GOMAXPROCS=2. Tests used local PostgreSQL 18, signed in-process service requests and controlled proof and payment counterparts. Other builds and service processes shared the machine. The timings include handler and database lock waits. Fixtures were ready before the barrier opened. Throughput divides all completed requests, including expected conflicts, by elapsed barrier time. Results do not estimate production capacity.

| Test and conflict | Requests | Success | HTTP 409 | Unexpected | Elapsed | Requests/s | Median | p95 | Maximum |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| TestMultiSellerCommitments, last available stock | 100 | 1 | 99 | 0 | 2670.62 ms | 37.44 | 2538.65 ms | 2582.69 ms | 2648.28 ms |
| TestCompanyFieldTeams, overlapping shifts | 100 | 1 | 99 | 0 | 680.82 ms | 146.88 | 635.00 ms | 671.57 ms | 676.89 ms |
| TestEquipmentRental, same asset and period | 2 | 1 | 1 | 0 | 108.99 ms | 18.35 | 14.79 ms | 108.99 ms | 108.99 ms |

The tests use nearest-rank percentiles. Two samples establish a rental exclusion check only. In the separate role pause check, eight requests had already begun proof readback. Pausing the role before releasing the responses blocked all eight. No reservation or stock movement was recorded. The winning stock hold was later released. The crew check counted exactly one shift for the contested worker. The rental fixture also rejected overlapping maintenance.

TestEvidenceSignalsPreserveOtherGrant, TestProviderUpgradePreservesLegacyArtisanIdentity and TestRejectedEvidenceReapplication ran in the same suite. It passed in 84.396 seconds. The upgraded backup restored its account, work records, 1,455 nodes and prior Owner event receipt. An invalidated common or category proof must not be reactivated by delayed events. Reapplication uses a fresh case while retaining its predecessor.

## Reproduction

Use a disposable integration database with the repository's test settings and the PostgreSQL client tools on PATH. From services/vendor-artisan-service run the following command.

```sh
GOWORK=off GOMAXPROCS=2 go test -p 1 -race -v -count=1 -timeout=20m -run 'TestRejectedEvidenceReapplication|TestProviderUpgradePreservesLegacyArtisanIdentity|TestMultiSellerCommitments|TestCompanyFieldTeams|TestEquipmentRental|TestRentalReservationContention|TestEvidenceSignalsPreserveOtherGrant' ./tests/integration
```

The CI evidence collector reads the contention lines from the Backend artifacts. Keep those results tied to their own SHA and runner environment.
