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

Local browser fixture run for the agreement checkpoint, one worker. Desktop Chromium measured 721 ms to launch, 274 ms for sign-in, 185 ms for personal workspace, 76 ms to open tools and 171 ms to switch. Mobile Chromium measured 883, 290, 248, 77 and 184 ms respectively. These are individual local samples. Production latency, large portfolios, native startup and memory require separate measurements.

The personal tenancy fixture suite on Windows measured desktop Chromium launch 842 ms, sign-in 288 ms, personal selection 188 ms, tool discovery 106 ms and switch 183 ms. Pixel 7 browser emulation measured 803, 395, 174, 80 and 188 ms respectively. These are isolated samples on a shared host. Native performance remains open.

Chromium fixtures on Windows during concurrent local builds, single observations in milliseconds. Desktop launch 713, sign-in 302, personal 219, open tools 88, switch workspace 298. Mobile browser launch 723, sign-in 279, personal 182, open tools 105, switch 238. These do not measure native or hosted performance.

The web fixture suite printed desktop Chromium timings of 1,108 ms for launch, 520 ms for sign-in, 267 ms for personal selection, 172 ms for tools and 298 ms to switch. Pixel 7 emulation measured 963, 399, 211, 102 and 263 ms respectively. These are individual local fixture runs under shared build load. They do not measure production latency or native performance.

Local Chromium fixtures in the 60-test run recorded launch, sign-in, Personal, tools and workspace switch in that order. Desktop 874 / 285 / 205 / 95 / 172 ms. Mobile viewport 840 / 380 / 225 / 107 / 508 ms. Single samples include automation overhead and exclude gateway latency.

The delivered-report run measured desktop 689 / 264 / 202 / 74 / 172 ms and Pixel viewport 723 / 287 / 187 / 87 / 296 ms for launch / sign-in / Personal / tools / switch. Local single samples against the fixture gateway.

The pre-calendar 70-case fixture run recorded desktop launch 731 ms, sign-in 292 ms, personal 180 ms, tools 78 ms and switch 163 ms. Mobile Chromium measured 696, 406, 207, 124 and 222 ms respectively. Single local samples only.

The 74-case hierarchy fixture run measured desktop launch 740 ms, sign-in 274 ms, personal 195 ms, tools 71 ms and switch 190 ms. Pixel 7 Chromium measured 978, 293, 262, 99 and 202 ms respectively. Single local observations under concurrent load. These are fixture measurements only.

Local Chromium sample with the isolated fixture and browser development server, one worker. Desktop launch 847 ms, sign-in 289 ms, personal 184 ms, tools 138 ms and switch 236 ms. Pixel 7 emulation 942, 385, 245, 152 and 395 ms respectively. These are single samples under concurrent host activity. See quality.spec.ts for start and end events. Production latency and native performance are still open.

Two-worker Playwright development fixture sample for the project milestone in milliseconds. Desktop Chromium launch 3201, sign-in 462, personal workspace 425, tools 140, switch 389. Pixel 7 emulation 823, 578, 288, 106 and 213 respectively. Single local observations, no production or device inference.

Project payment checkpoint, single local Playwright fixture sample in ms (launch, sign in, personal, tools, switch). Desktop Chromium 2382, 464, 337, 110, 215. Pixel 7 emulation 950, 326, 264, 103, 183. These timings do not establish device or production performance.

Development sample on 5690e516 using local isolated data and two Chromium workers, in milliseconds. Desktop launch 2478, sign-in 475, personal selection 275, open tools 145, workspace switch 208. Pixel 7 emulation launch 1459, sign-in 592, personal selection 298, open tools 121, switch 265. This sample does not establish production latency or native-device performance.
