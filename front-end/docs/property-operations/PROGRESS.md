# Implementation progress

Baseline staging revision was `7eafaa28cce5328533fc3c421a0529c92ed7c5f0`. The repository audit and baseline inventory were recorded at `f3c8a25b`. This register accompanies the implementation on staging. The reports and hosted build baseline was `822bf0bf`. The following staging changes add signed-gateway browser coverage, retry-safe company creation, reviewed API actor boundaries and the simulator target correction.

Milestone 0 has a reproducible 4,613-operation inventory and repository audit. Milestones 1–3 have client foundations, brand, canonical sign-in, workspace picker, initial dashboards and a web walkthrough. Milestones 4–5 have connected personal property drafting, company property reads, initial listing lifecycle controls and web tenancy and rent readback. Milestone 6 has personal reservation readback. Milestone 7 has initial professional discovery and property-scoped quote requests. Personal maintenance request creation and initial report generation are also connected. Full Phase 1 and Phase 2 acceptance is open.

See the dated test evidence and the latest checkpoint below.

[Remaining gaps](21-REMAINING-GAPS.md) · [Test evidence](19-TEST-EVIDENCE.md)

## Resumed from 8c1c3859

CI investigation linked Backend 52584304220 to the administration fixture exhausting PostgreSQL during the listing scenario. The next two scenarios attempted to recreate an already active HOTEL policy. The fixture now budgets three connections per pool and creates that policy once in the parent. All eight subtests passed on a fresh PostgreSQL 18 instance limited to 100 connections (323.23 seconds, local Windows service binaries without race instrumentation). No production policy or database limits changed.

The platform log also contained two skipped frontend process tests. A required Ownesto process runner now provisions both clients and the emulator and checks those tests against the same full inventory. All four process logs are required for current evidence. Professional Services acceptance 52584303835 depended on the failed platform run. Flutter downloads now use bounded retries and cached dependencies after DNS resolution failed for the Flutter engine stamp on iOS. Hosted confirmation is pending. Local checks passed 18 CI evidence tests, five offline topology tests, staging catalogue and Professional Services document consistency.

## Milestones 2 and 4 · verification and evidence

Resumed from 8c1c3859. CI fixture corrections began at 48390e2c. The new fourth runner also needs the staging overlay change at 0f35e95f. The first hosted emulator wait timed out before the client tests. Start the emulator after compilation and require boot confirmation and diagnostics.

Flutter now supports private file picking, receipt retry, scan checks, submission and review history before personal workspace entry. Both clients support attaching authority documents to a personal property and a separate claim submission. The Windows-hosted Android API 35 process test passed registration through identity verification and opening the imported personal workspace (170.37 s). The production Next.js process test passed account setup, signed evidence, property creation and ownership verification (44.19 s). The tests use isolated PostgreSQL, actual service processes, a loopback mail recipient, in-memory object storage and a sandbox decision provider. Flutter analysis and 64 tests passed. Web lint, type checking and production build passed.

All 4,613 method/path pairs have a proposed disposition using the origin permission index, contracts and gateway actor boundaries. Of 1,883 provisionally required operations, 88 have at least one client mapping. None has the complete acceptance evidence across platforms. The stricter acceptance command requires screen and platform evidence. The automatic classifications still need per-handler review.

## Personal home, guided first draft and previous identity

Based on staging eb6a0e3324f4a22954303289732da0c387ca3ecc. Personal dashboard, status filters and interactive first-draft completion ran through the production Next.js and Android API 35 clients against the signed gateway. TestOwnestoBrowserRegistrationRealProcess passed in 41.73 seconds including dashboard preference readback. TestOwnestoAndroidSignInRealProcess passed in 287.49 seconds including identity and property evidence, claim decision, guide completion, company creation and sign-out. Android uses the canonical account to request the owner grant while requiring a current personal scope. The native layout editor and later validation and identity-link changes still need signed rehearsal. Both clients implement previous company identity attachment. Its evidence is limited to fixtures. Flutter analysis, 68 Flutter tests, web lint, production build and 22 Chromium fixture tests passed.

[Hosted frontend](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52708245912) passed at eb6a0e33 including the iPhone launch. Backend job 163124800513 failed because the emulator could not find the AVD. The next revision shares ANDROID_AVD_HOME and confirms discovery before building. Rerun evidence is pending.

91 provisional client mappings leave 1,792 required mappings outstanding. Continue with account recovery, browser session durability, company verification and invitation lifecycle. Verify previous identity attachment with two isolated identities. The remaining commercial modules, staff permissions, native parity, J01–J30 acceptance and deployment checks in 21-REMAINING-GAPS.md remain open.

## Recovery and coordinated browser sessions

Based on staging e6c7476d800442a8f5acfb4c13591ae3854e3c0b. Android API 35 passed TestOwnestoAndroidSignInRealProcess in 316.33 seconds including a second cold restart during recovery, two evidence uploads, review readback and cancellation. The production web test passed the recovery journey in 36.10 seconds. With encrypted session storage it passed again in 43.40 seconds including a second Next.js worker, four simultaneous reads during refresh and removal of the shared session on logout. The test used the signed gateway and disposable PostgreSQL, mail, media and verification fixtures. Recovery approval, waiting-period completion and iOS acceptance remain open.

Hosted process job 163134287434 created the emulator and passed the browser journey. ADB was missing from PATH in the subsequent Go step. Export the SDK platform tools through GITHUB_PATH and require device readiness in that step. Continue with representative company verification, staff invitations, business access and the remaining module and test registers. No live service was activated.

## Company verification and initial staff access

Based on staging 50d5da10f9015f4c84baf167fd82744493824d43. The signed gateway browser journey passed in 56.69 seconds, including opening a draft company, recent MFA, initial invitation, revocation, certificate review, authorised business entry and the 403 for an unapproved privilege change after activation. All 22 Chromium fixtures passed. Flutter analysis and 71 tests passed. Android API 35 passed the signed company review and entry in 393.63 seconds before the initial team screen was added. These runs used disposable PostgreSQL and isolated mail, storage and decision providers. The local Go binaries ran without race instrumentation on Windows.

[Frontend CI on 50d5da10](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52713598216) passed including iOS simulator smoke. [Backend Ownesto job](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52713597979/job/163141879070) passed browser recovery but timed out awaiting Android mail. The Android harness now checks the exact synthetic recipient before requesting a fresh code and allows bounded delivery time. Hosted confirmation is open.

105 client mappings leave 1,778 provisionally required operations without client mappings. Check the latest signed Android team rehearsal and hosted process jobs. Next extend mobile listing operations, tenancy and hospitality, exercise invitation acceptance and independent approvals, and close the remaining workflows and evidence in the numbered registers. The API acceptance gate remains open.
