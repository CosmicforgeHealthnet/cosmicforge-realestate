# Performance

The workspace lists page records using gateway cursors. The personal dashboard uses a server aggregate instead of querying individual properties. Business analytics requests one property and period. The clients clear obsolete view data on workspace change and the browser cancels obsolete queries.

Five local Chromium runs at 390 × 844 reached the sign-in heading in 414, 464, 488, 618 and 3,336 ms on the Windows development preview. The median was 488 ms. These timings include browser navigation and frontend rendering. First usable dashboard, large portfolios, chart responsiveness, memory and lower-end device benchmarks remain unmeasured. No performance target has been certified.

## Local fixture sample

One Windows development-server run per Chromium profile after the tool directory was added. Values in milliseconds include Playwright interaction time. The sign-in interval starts at identifier entry and ends at the personal workspace button. Personal includes choosing the workspace and dismissing welcome through the draft count. Tools ends at search focus. Switching ends at the staff overview heading. These are exploratory timings, with competing processes and different cache states. No service latency or production capacity conclusion follows.

| Profile | Launch to identifier | Sign-in | Personal | Open tools | Switch |
|---|---:|---:|---:|---:|---:|
| Desktop Chromium | 2594 | 541 | 460 | 79 | 449 |
| Mobile Chromium | 882 | 377 | 371 | 107 | 240 |

Reproduce with npm run test:e2e -- quality.spec.ts from apps/property-operations/web. The test attaches fixture-timings-ms. Native devices, memory, bandwidth, large portfolios and production benchmarks remain open.
