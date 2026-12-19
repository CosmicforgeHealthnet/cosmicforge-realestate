# Load and conflict results

## Replacement build cff365a

[Tests and artifact hashes](checkpoint-cff365a.json) cover the updated image and module name. Role pause blocked all 100 attempts while eight or more were in flight. All four scenarios passed the same evidence checks as the original component. These are measurements from isolated race-enabled runners.

```text
contention=stock requests=100 outcomes=map[200:1 409:99] elapsed=1.796238848s requests_per_second=55.67 p50=1.676863623s p95=1.715574546s max=1.783208565s os=linux arch=amd64 cpus=4 gomaxprocs=4
contention=stock requests=100 outcomes=map[200:1 409:99] elapsed=1.82296145s requests_per_second=54.86 p50=1.690958325s p95=1.745223193s max=1.81721656s os=linux arch=amd64 cpus=4 gomaxprocs=4
contention=crew requests=100 outcomes=map[201:1 409:99] elapsed=336.836174ms requests_per_second=296.88 p50=297.845051ms p95=324.088385ms max=334.178763ms os=linux arch=amd64 cpus=4 gomaxprocs=4
contention=otp requests=12 outcomes=map[200:1 400:11] elapsed=41.424455ms requests_per_second=289.68 p50=36.670246ms p95=41.399087ms max=41.399087ms os=linux arch=amd64 cpus=4 gomaxprocs=4
contention=rental requests=2 outcomes=map[200:1 409:1] elapsed=80.865121ms requests_per_second=24.73 p50=11.411729ms p95=80.855394ms max=80.855394ms os=linux arch=amd64 cpus=4 gomaxprocs=4
contention=rental requests=100 outcomes=map[200:1 409:99] elapsed=1.702678966s requests_per_second=58.73 p50=1.661630836s p95=1.691104072s max=1.69878683s os=linux arch=amd64 cpus=4 gomaxprocs=4
contention=rental requests=2 outcomes=map[200:1 409:1] elapsed=81.712456ms requests_per_second=24.48 p50=10.783593ms p95=81.702104ms max=81.702104ms os=linux arch=amd64 cpus=4 gomaxprocs=4
contention=rental requests=2 outcomes=map[200:1 409:1] elapsed=81.0702ms requests_per_second=24.67 p50=11.616722ms p95=81.047656ms max=81.047656ms os=linux arch=amd64 cpus=4 gomaxprocs=4
contention=rental requests=2 outcomes=map[200:1 409:1] elapsed=82.153082ms requests_per_second=24.34 p50=11.246892ms p95=82.119638ms max=82.119638ms os=linux arch=amd64 cpus=4 gomaxprocs=4
contention=rental requests=2 outcomes=map[200:1 409:1] elapsed=88.006825ms requests_per_second=22.73 p50=11.794673ms p95=87.994368ms max=87.994368ms os=linux arch=amd64 cpus=4 gomaxprocs=4
contention=emergency-follow-up requests=12 outcomes=map[200:1 409:11] elapsed=26.904667ms requests_per_second=446.02 p50=21.672138ms p95=26.822344ms max=26.822344ms os=linux arch=amd64 cpus=4 gomaxprocs=4
contention=crew requests=100 outcomes=map[201:1 409:99] elapsed=347.888657ms requests_per_second=287.45 p50=304.292231ms p95=334.842511ms max=338.822777ms os=linux arch=amd64 cpus=4 gomaxprocs=4
contention=stock requests=100 outcomes=map[200:1 409:99] elapsed=1.812542399s requests_per_second=55.17 p50=1.682887329s p95=1.738195729s max=1.807960207s os=linux arch=amd64 cpus=4 gomaxprocs=4
contention=gateway_stock requests=100 outcomes=map[201:1 409:99] elapsed=532.394126ms requests_per_second=187.83 p50=514.907795ms p95=530.12387ms max=531.756939ms os=linux arch=amd64 cpus=4 gomaxprocs=4
contention=gateway_coupon requests=2 outcomes=map[200:1 409:1] elapsed=199.600949ms requests_per_second=10.02 p50=155.272942ms p95=199.542378ms max=199.542378ms os=linux arch=amd64 cpus=4 gomaxprocs=4
```


## Staging 113a917

The [same-SHA record](checkpoint-113a917.json) includes the four contention scenarios. Stock, equipment and crew each admitted one claimant and rejected the remaining 99. The role-pause run admitted none. Median, p95 and maximum duration are for the observed test machine and include contention. These results provide no estimate of production capacity.

```text
contention=stock requests=100 outcomes=map[200:1 409:99] elapsed=2.398148044s requests_per_second=41.70 p50=2.262144573s p95=2.304756973s max=2.38859349s os=linux arch=amd64 cpus=4 gomaxprocs=4
contention=stock requests=100 outcomes=map[200:1 409:99] elapsed=2.31403152s requests_per_second=43.21 p50=2.187922448s p95=2.217634395s max=2.294806382s os=linux arch=amd64 cpus=4 gomaxprocs=4
contention=crew requests=100 outcomes=map[201:1 409:99] elapsed=458.590767ms requests_per_second=218.06 p50=437.613888ms p95=454.802741ms max=456.81199ms os=linux arch=amd64 cpus=4 gomaxprocs=4
contention=otp requests=12 outcomes=map[200:1 400:11] elapsed=51.205546ms requests_per_second=234.35 p50=46.44258ms p95=51.162091ms max=51.162091ms os=linux arch=amd64 cpus=4 gomaxprocs=4
contention=rental requests=2 outcomes=map[200:1 409:1] elapsed=103.570269ms requests_per_second=19.31 p50=26.269493ms p95=103.497611ms max=103.497611ms os=linux arch=amd64 cpus=4 gomaxprocs=4
contention=rental requests=100 outcomes=map[200:1 409:99] elapsed=2.000614547s requests_per_second=49.98 p50=1.945014151s p95=1.979404345s max=1.997240779s os=linux arch=amd64 cpus=4 gomaxprocs=4
contention=rental requests=2 outcomes=map[200:1 409:1] elapsed=102.24529ms requests_per_second=19.56 p50=23.646017ms p95=102.229569ms max=102.229569ms os=linux arch=amd64 cpus=4 gomaxprocs=4
contention=rental requests=2 outcomes=map[200:1 409:1] elapsed=102.057726ms requests_per_second=19.60 p50=15.477897ms p95=102.044065ms max=102.044065ms os=linux arch=amd64 cpus=4 gomaxprocs=4
contention=rental requests=2 outcomes=map[200:1 409:1] elapsed=109.461487ms requests_per_second=18.27 p50=25.012499ms p95=109.438643ms max=109.438643ms os=linux arch=amd64 cpus=4 gomaxprocs=4
contention=rental requests=2 outcomes=map[200:1 409:1] elapsed=102.545212ms requests_per_second=19.50 p50=24.808158ms p95=102.532359ms max=102.532359ms os=linux arch=amd64 cpus=4 gomaxprocs=4
contention=emergency-follow-up requests=12 outcomes=map[200:1 409:11] elapsed=39.06124ms requests_per_second=307.21 p50=32.595055ms p95=38.338915ms max=38.338915ms os=linux arch=amd64 cpus=4 gomaxprocs=4
contention=crew requests=100 outcomes=map[201:1 409:99] elapsed=426.3288ms requests_per_second=234.56 p50=390.752018ms p95=417.043658ms max=424.586549ms os=linux arch=amd64 cpus=4 gomaxprocs=4
contention=stock requests=100 outcomes=map[200:1 409:99] elapsed=2.32342772s requests_per_second=43.04 p50=2.175408373s p95=2.233330819s max=2.32091464s os=linux arch=amd64 cpus=4 gomaxprocs=4
contention=gateway_stock requests=100 outcomes=map[201:1 409:99] elapsed=625.582787ms requests_per_second=159.85 p50=546.790822ms p95=617.086293ms max=621.854014ms os=linux arch=amd64 cpus=4 gomaxprocs=4
contention=gateway_coupon requests=2 outcomes=map[200:1 409:1] elapsed=191.299427ms requests_per_second=10.45 p50=109.242361ms p95=191.254195ms max=191.254195ms os=linux arch=amd64 cpus=4 gomaxprocs=4
```


## Staging commit ce45664af9fc18f1cf8e1c66e93c876947bf1629

The [Backend run](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/50385631088) passed with PostgreSQL 16, Redis and independent race-instrumented processes. These are the contention measurements extracted from its Provider and gateway artifacts. Latencies are for the observed test population. The two-request samples cannot estimate production tail latency.

```text
contention=stock requests=100 outcomes=map[200:1 409:99] elapsed=2.129224285s requests_per_second=46.97 p50=2.002586511s p95=2.041947019s max=2.117446607s os=linux arch=amd64 cpus=4 gomaxprocs=4
contention=otp requests=12 outcomes=map[200:1 400:11] elapsed=45.237075ms requests_per_second=265.27 p50=38.365198ms p95=45.210675ms max=45.210675ms os=linux arch=amd64 cpus=4 gomaxprocs=4
contention=rental requests=2 outcomes=map[200:1 409:1] elapsed=91.283683ms requests_per_second=21.91 p50=18.185623ms p95=91.276242ms max=91.276242ms os=linux arch=amd64 cpus=4 gomaxprocs=4
contention=rental requests=2 outcomes=map[200:1 409:1] elapsed=87.657398ms requests_per_second=22.82 p50=11.530001ms p95=87.644007ms max=87.644007ms os=linux arch=amd64 cpus=4 gomaxprocs=4
contention=rental requests=2 outcomes=map[200:1 409:1] elapsed=84.552735ms requests_per_second=23.65 p50=17.551627ms p95=84.537993ms max=84.537993ms os=linux arch=amd64 cpus=4 gomaxprocs=4
contention=rental requests=2 outcomes=map[200:1 409:1] elapsed=91.343481ms requests_per_second=21.90 p50=19.966515ms p95=91.329229ms max=91.329229ms os=linux arch=amd64 cpus=4 gomaxprocs=4
contention=emergency-follow-up requests=12 outcomes=map[200:1 409:11] elapsed=31.958685ms requests_per_second=375.48 p50=25.745312ms p95=31.906647ms max=31.906647ms os=linux arch=amd64 cpus=4 gomaxprocs=4
contention=crew requests=100 outcomes=map[201:1 409:99] elapsed=381.108835ms requests_per_second=262.39 p50=354.441594ms p95=372.125509ms max=376.060141ms os=linux arch=amd64 cpus=4 gomaxprocs=4
contention=gateway_stock requests=100 outcomes=map[201:1 409:99] elapsed=298.785939ms requests_per_second=334.69 p50=275.200934ms p95=295.84611ms max=297.15003ms os=linux arch=amd64 cpus=4 gomaxprocs=4
contention=gateway_coupon requests=2 outcomes=map[200:1 409:1] elapsed=143.702862ms requests_per_second=13.92 p50=126.388303ms p95=143.636606ms max=143.636606ms os=linux arch=amd64 cpus=4 gomaxprocs=4
```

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
