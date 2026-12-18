# Load and conflict results

## Staging commit ce064dcd447ad193a65f0ce10806cab92898cc42

The [Provider job](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/50367736165/job/155386205223) passed on a GitHub-hosted Linux amd64 runner with four logical CPUs, GOMAXPROCS 4, race detection, PostgreSQL 16 and Redis. These are simultaneous requests against a disposable migrated database through revision 95. Work starts at the same barrier. The count includes all responses, including correct refusals. Percentiles use nearest rank.

| Test | Requests | Winners | Conflicts | Unexpected | Elapsed ms | Requests/s | Median ms | p95 ms | Maximum ms |
| --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |
| TestMultiSellerCommitments | 100 | 1 | 99 | 0 | 2845.32 | 35.15 | 2704.31 | 2741.55 | 2825.19 |
| TestCompanyFieldTeams | 100 | 1 | 99 | 0 | 457.68 | 218.49 | 427.75 | 451.21 | 455.27 |
| TestEquipmentRental | 2 | 1 | 1 | 0 | 108.70 | 18.40 | 15.46 | 108.69 | 108.69 |
| TestSiteDeliveredEquipmentRental | 2 | 1 | 1 | 0 | 106.16 | 18.84 | 24.00 | 106.14 | 106.14 |
| TestFailedRentalDelivery | 2 | 1 | 1 | 0 | 107.08 | 18.68 | 26.16 | 107.07 | 107.07 |
| TestReferredPartialRentalRefund | 2 | 1 | 1 | 0 | 107.13 | 18.67 | 25.09 | 107.11 | 107.11 |

The stock test also pauses the applicable role during eight outstanding proof checks. None may proceed or mutate stock. Competing offers must leave exactly one shift. For rentals, the two requests concern the same equipment and period. Their latency samples describe those individual tests only. A successful response represents a hold or shift, never a completed payment. These tests establish database and handler behavior under contention. Production traffic, live payment rails and geographic latency are outside the measurement.

## Additional local runs

The 687.20 second commerce process run used a local gateway and independent race-enabled services. One of 100 competing requests reserved the final bag, 99 received a stock conflict and none returned an unexpected status. Throughput was 278.86 requests per second, with median 301.56 ms and p95 353.20 ms. The two simultaneous coupon requests yielded one acceptance and one conflict, with median 738.38 ms and maximum 989.59 ms. This sample measures one promotion race.

The later Provider database run through migration 115 used two logical Go processors. Of 100 concurrent calls, one succeeded and 99 were refused. Throughput was 42.73 requests per second, with median 2204.32 ms, p95 2238.27 ms and maximum 2296.30 ms. The test also refused eight pending requests after a role pause. This run overlapped other local test activity. Gateway and direct database results use different binaries and concurrency conditions.

The [local environment and reproduction instructions](../vendor-artisan-load.md) describe the barrier, Go flags, hardware and earlier measurements. On the same Windows system with migrations through 97 the six-test suite passed in 46.276 seconds. Of 100 stock requests one succeeded, 99 returned 409 and none failed unexpectedly. Elapsed time was 2061.73 ms. Median, p95 and maximum were 1929.43, 1971.61 and 2061.73 ms.

After migration 101 the seven pricing and sales tests passed in 56.198 seconds. The stock run returned one success, 99 conflicts, zero unexpected errors, 32.31 requests/s and 3095.17 ms elapsed. Median, p95 and maximum were 2902.20, 2952.35 and 3022.72 ms. All eight paused requests were blocked. These runs shared the machine with other builds. Use a fresh capture for the final commit.

## Public gateway contention on 18 December

The isolated compatibility run used Windows race binaries, independent service processes and disposable data. One of 100 competing requests reserved the final bag, and 99 received a stock conflict. Elapsed time was 319.896 ms at 312.60 requests/s. Median latency was 245.8742 ms and p95 was 317.072 ms. For one remaining coupon redemption, one checkout succeeded and one received a promotion conflict in 155.9742 ms. Median latency was 134.1604 ms and p95 was 155.9742 ms. The same run later timed out on a separate delegated invoice check. These measurements cover the individual races only.

A separate local integration test verified one account and one session for 12 concurrent submissions of one code. Eleven submissions failed with HTTP 400. Total time was 85.9836 ms at 139.56 requests/s, median 56.8457 ms and p95 83.3961 ms.

## Evidence retention

Use the [staging collector](../../../scripts/ci/provider-evidence.py) and the original Backend artifacts for the same SHA. Check the names, platform, CPU count, outcomes, timings, queue counts and exact package test results. A missing result or a successful job on a different commit cannot certify J43. Keep event details, call bodies and credentials out of the report.
