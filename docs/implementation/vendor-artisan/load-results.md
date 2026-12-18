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

The [local environment and reproduction instructions](../vendor-artisan-load.md) describe the barrier, Go flags, hardware and earlier measurements. On the same Windows system with migrations through 97 the six-test suite passed in 46.276 seconds. Of 100 stock requests one succeeded, 99 returned 409 and none failed unexpectedly. Elapsed time was 2061.73 ms. Median, p95 and maximum were 1929.43, 1971.61 and 2061.73 ms.

After migration 101 the seven pricing and sales tests passed in 56.198 seconds. The stock run returned one success, 99 conflicts, zero unexpected errors, 32.31 requests/s and 3095.17 ms elapsed. Median, p95 and maximum were 2902.20, 2952.35 and 3022.72 ms. All eight paused requests were blocked. These runs shared the machine with other builds. Use a fresh capture for the final commit.

## Evidence retention

Use the [staging collector](../../../scripts/ci/provider-evidence.py) and the original Backend artifacts for the same SHA. Check the names, platform, CPU count, outcomes, timings, queue counts and exact package test results. A missing result or a successful job on a different commit cannot certify J43. Keep event details, call bodies and credentials out of the report.
