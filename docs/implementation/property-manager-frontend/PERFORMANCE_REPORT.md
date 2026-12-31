# Performance evidence

Local Windows production builds report Vite bundle sizes. Bundle size is not a user timing measurement. The test browser uses localhost and simulated records. No field LCP, INP or CLS verdict is available. P167 now filters and pages in PostgreSQL before expanding task counts. P056 uses aggregate counts and loads at most 50 records for quick actions.

Before release measure representative cold starts, navigation and form interactions on constrained devices, then repeat with 100 and 1,000 authorised properties and deep histories. Record device, throttling, sample count and percentile. Required targets are LCP at most 2.5 seconds, INP at most 200 ms and CLS at most 0.1.

## Local portfolio measurements

On Windows, Intel Core i7-11370H, Chromium 156.0.8078.4 via Playwright at 1366 × 900. Five authenticated warm navigations per size through the production web build and session server on localhost, with the gateway fixture. No network or CPU throttling. web-vitals 6.2.3 ran only in the test. Each iteration opened Portfolio, paged, searched the last reference, cleared the search and navigated away. Time to visible count includes test automation. See [samples](evidence/portfolio-metrics.json). Nearest rank 75th percentiles below.

|Records|LCP ms|INP ms|CLS|Visible count ms|
|---:|---:|---:|---:|---:|
|100|96|16|0|109|
|1,000|72|16|0|107|

To repeat after the production build set PM_MEASURE=1 and run `npx playwright test --project chromium -g "searches all visible"` in the web project. The samples meet the numeric targets for this lab run only. Cold devices, production traffic, slow networks and other modules remain unmeasured.

Separately, TestLargeMandatePortfolio in pm-pages2 used PostgreSQL 18 and real service handlers, one run per size with synthetic mandates. Traversing 50-record pages plus an empty page took 22.50 ms for 100 and 112.45 ms for 1,000. Dashboard responses took 19.80 ms and 11.01 ms. No gateway or browser was in that measurement. No inference about scaling from two samples.

Vite production build after route splitting measured 314.32 KB entry JavaScript, 102.35 KB gzip, plus lazy modules for business workflows and security. This is emitted size. The earlier web-vitals samples predate this change. A Playwright assertion verifies that reordering sections does not request P056 or P068 again.

Single-machine PostgreSQL rerun pm-paging-all with concurrent service work. The 100-property traversal took 25.49 ms and its dashboard took 19.92 ms. At 1,000 properties the corresponding times were 121.95 ms and 36.91 ms. These are service integration timings without browser rendering. TestManagedReservationsLimitDisclosure read a 100-row page and a 20-row page with equal arrival dates, exposing seven fields and excluding all 120 other-property stays.

pm-calreg passed the PostgreSQL calendar case in TestFieldworkInspectionPortfolioDashboardAndOffline. It included 1,001 visits with identical start times and a cancelled control on 31 March 2030, a 23-hour day in Europe/Rome. Pages of 500, 500 and 1 records returned once each without duplicates. Observed local request and decode times were 87.65, 97.06 and 75.29 ms respectively. These are individual samples on a shared Windows host.

P146 history checked 1,001 personal notices with equal timestamps in 11 pages and a concurrent newer insert. TestManagerNotificationHistoryPages observed 64.6723 ms on a local PostgreSQL integration harness for the traversal including the insert and an isolation check. One sample, excluding browser and network costs.
