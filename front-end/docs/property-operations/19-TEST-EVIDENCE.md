# Test evidence

| Layer | Result |
|---|---|
| Historical owner prototype baseline | 30 web unit tests passed and one existing dashboard accessible-name assertion failed. Prototype code is preserved. |
| Flutter local baseline and new entry | Flutter analysis and 62 tests passed on Windows. The tests include passwordless widgets, contact and notification gateway fixtures and company idempotency at the HTTP boundary. |
| Browser | Production build, type checking and lint passed. 20 Chromium fixture cases passed across desktop and Pixel 7 emulation. They include session restoration, workspace isolation, chart-to-filtered records, listing gating, professional quotes, maintenance, reservation and report readback, and company creation replay with an unchanged idempotency key. |
| Live browser and signed gateway | `TestOwnestoBrowserRegistrationRealProcess` passed using the normal production Next.js entry, disposable backend services, PostgreSQL and SMTP capture. It exercised registration, email OTP, authenticator enrolment, session restoration, signed identity evidence upload, verified status, personal workspace import, dashboard readback, first property draft, company creation and sign-out. The initial execution identified a missing company request key, corrected in both clients. The storage CORS fixture allows the exact loopback frontend origin. |
| Service integration | Five targeted Go service cases covering identity, companies/contact changes, recovery, restrictions and professional work passed with isolated PostgreSQL 18. Four gateway routing tests passed. |
| Cross-service process suite | `TestPOJ26CompanyWorkspaceReviewRealProcess` passed. `TestProfessionalUnifiedIdentityRealProcess` passed the workspace and role-isolation subtests. Its last subtest timed out waiting for phone confirmation because the Windows SMTP fallback only captures email. |
| Android | Local ARM64 debug packaging and signature verification succeeded. On a Pixel 7 emulator running Android 15, theme settings survived restart, followed system appearance and the registration form displayed validation. After correcting the company sheet safe area, `TestOwnestoAndroidSignInRealProcess` passed against the signed gateway for passwordless sign-in, session restoration, company creation and sign-out. Physical-device and remaining native journeys are open. |
| iOS | [Ownesto frontend on `e64734a9`](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52581661683) passed Flutter tests, the Xcode simulator build, iPhone launch and welcome screenshot capture. The simulator app and screenshot are in the workflow artifact. The app uses iOS 14 as its minimum because the current file picker requires it. Authenticated iOS and physical-device journeys remain open. |
| Accessibility | No axe-core violations were found in 12 automated scans of public screens. Authenticated coverage and manual assistive-technology testing are open. |

Test fixtures remain isolated from the normal application. The signed gateway exercise used development services and sandbox providers.

## Signed gateway extension on 30 December 2026

* TestOwnestoAndroidSignInRealProcess passed on a dedicated Android 15 emulator. Registration, email OTP, authenticator enrolment, recovery-code acknowledgement, logout, fresh OTP and MFA sign-in, secure process restart, Android document selection, signed PUT, identity review, verified personal workspace import and selection, switch, company creation and logout took 170.37 seconds.
* TestOwnestoBrowserRegistrationRealProcess passed in 44.19 seconds. The production web test now also attaches a synthetic certificate to the new property, submits its claim explicitly and checks the verification decision.
* TestAdministrationAcrossServices passed all eight scenarios with 100 PostgreSQL connections and three per pool. Local service binaries ran without race instrumentation on Windows. The hosted race job is separate.
* The 64 Flutter tests include two new file and credential isolation tests. No authenticated iOS journey or live identity provider has been tested.

## Personal home, guided first draft and previous identity

Based on staging eb6a0e3324f4a22954303289732da0c387ca3ecc. Personal dashboard, status filters and interactive first-draft completion ran through the production Next.js and Android API 35 clients against the signed gateway. TestOwnestoBrowserRegistrationRealProcess passed in 41.73 seconds including dashboard preference readback. TestOwnestoAndroidSignInRealProcess passed in 287.49 seconds including identity and property evidence, claim decision, guide completion, company creation and sign-out. Android uses the canonical account to request the owner grant while requiring a current personal scope. The native layout editor and later validation and identity-link changes still need signed rehearsal. Both clients implement previous company identity attachment. Its evidence is limited to fixtures. Flutter analysis, 68 Flutter tests, web lint, production build and 22 Chromium fixture tests passed.

[Hosted frontend](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52708245912) passed at eb6a0e33 including the iPhone launch. Backend job 163124800513 failed because the emulator could not find the AVD. The next revision shares ANDROID_AVD_HOME and confirms discovery before building. Rerun evidence is pending.

91 provisional client mappings leave 1,792 required mappings outstanding. Continue with account recovery, browser session durability, company verification and invitation lifecycle. Verify previous identity attachment with two isolated identities. The remaining commercial modules, staff permissions, native parity, J01–J30 acceptance and deployment checks in 21-REMAINING-GAPS.md remain open.

## Recovery and coordinated browser sessions

Based on staging e6c7476d800442a8f5acfb4c13591ae3854e3c0b. Android API 35 passed TestOwnestoAndroidSignInRealProcess in 316.33 seconds including a second cold restart during recovery, two evidence uploads, review readback and cancellation. The production web test passed the recovery journey in 36.10 seconds. With encrypted session storage it passed again in 43.40 seconds including a second Next.js worker, four simultaneous reads during refresh and removal of the shared session on logout. The test used the signed gateway and disposable PostgreSQL, mail, media and verification fixtures. Recovery approval, waiting-period completion and iOS acceptance remain open.

Hosted process job 163134287434 created the emulator and passed the browser journey. ADB was missing from PATH in the subsequent Go step. Export the SDK platform tools through GITHUB_PATH and require device readiness in that step. Continue with representative company verification, staff invitations, business access and the remaining module and test registers. No live service was activated.

## Company verification and initial access

Based on staging 50d5da10f9015f4c84baf167fd82744493824d43. The signed gateway browser journey passed in 56.69 seconds, including opening a draft company, recent MFA, initial invitation, revocation, certificate review, authorised business entry and the 403 for an unapproved privilege change after activation. All 22 Chromium fixtures passed. Flutter analysis and 71 tests passed. Android API 35 passed the signed company review and entry in 393.63 seconds before the initial team screen was added. These runs used disposable PostgreSQL and isolated mail, storage and decision providers. The local Go binaries ran without race instrumentation on Windows.

[Frontend CI on 50d5da10](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52713598216) passed including iOS simulator smoke. [Backend Ownesto job](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52713597979/job/163141879070) passed browser recovery but timed out awaiting Android mail. The Android harness now checks the exact synthetic recipient before requesting a fresh code and allows bounded delivery time. Hosted confirmation is open.
