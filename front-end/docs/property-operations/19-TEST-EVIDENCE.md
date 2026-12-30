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

## Personal operations and company performance

Base revision ed700c3d193c36700dd87d6d9a4df7debf3a7102. [Hosted process job](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52717626129/job/163155821383) passed both signed journeys with race instrumentation at that revision. Android completed registration, identity review, property evidence, draft team reads, company verification and recovery in 478.89 s. Browser completed in 82.24 s. [Frontend checks](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52717626219) include simulator launch. The professional process job passed too. The full Backend and downstream Professional Services acceptance checks require their own results.

The subsequent working tree passed local web lint and production build, 22 desktop and mobile-width Chromium fixture tests, Flutter analysis, 82 Flutter tests and inventory drift. TestOwnestoBrowserRegistrationRealProcess passed in 90.73 s with signed service processes, disposable PostgreSQL 18, loopback mail, test media and sandbox verification. The journey saved changed property details, added a building and child unit, renamed the child and read history. It confirmed a rental draft, minimum term, NGN price and denied publication without ready photos, queried empty tenancy and reservation pages, created a repair, ran a portfolio report, requested a PDF, read report status and queried the personal professional directory and quote requests. It did not download a generated PDF, publish a listing, submit a professional quote or settle a charge.

The extended local Android run encountered an Android System UI dialog, an accessibility node that grouped the empty tenancy label with other text, and intermittent gateway 503 responses on the Windows host. The test matches complete accessibility lines and the empty state has a separate live region. These local runs are not passes. Native report storage, business performance, property management and professional request tests include isolated HTTP or model fixtures only.

## Listing photography and publication

After 38cd282914d1f94cb1b97527262e3666578a3df8 and staging documentation update 77d5a8a9, personal property registration for professional requests and the listing photo editor are available on both clients. Choose a JPEG or PNG, upload privately, check scan status, attach, select the cover and save the listing version. Removing an existing property media link is separate from changing the listing selection. The review step uses server preview eligibility and prevents owner publication of an administrative pause. The service can publish a draft through READY_FOR_REVIEW within a single command.

Web lint, production build, 22 Chromium fixtures, Flutter analysis, 85 tests and inventory drift passed. The isolated production web journey TestOwnestoBrowserRegistrationRealProcess passed in 49.80 s, including origin import, three test photos, cover selection, preview, publication and pause. Android listing editor tests include a delayed pricing response to guard against repeated loads. Native media selection, link removal and publication still require device verification. Hosted platform and provider jobs on ed700c3d were cancelled after a subsequent staging push.

114 operations have a client mapping (113 web and 114 Flutter). Of 1,883 provisionally required, 1,769 remain unmapped. Run the extended signed Android journey and check hosted results at the new head. Continue with availability, commercial terms and the outstanding owner and company journeys in the gaps register. Internal acceptance remains open.

## Market availability, customer cost and version history

Staging advanced through c91c3e61b9a4f4a5a07099bce1416f682700be71 and the Property Manager contract change 81ad0507. Regenerating the domain contracts at ec098bfc2ff06d1e743b4782e4c15cd4361a2675 corrected the truncated manager fee remedy reason pattern in the admin schema and command registry. Central admin and Property Manager API documentation tests and the local domain generator check passed.

Both listing editors use the availability version, limit edits to service transitions and owner-controlled states, and require explicit confirmation before a missed freshness check can resume publication. Cost previews come from the owner calculator and separate refundable amounts, recurring amounts and optional extras. Publication and price history and same-property draft copies are available. No checkout or payment is initiated.

TestOwnestoBrowserRegistrationRealProcess passed on the production build in 144.08 seconds after the price history parser was corrected. The browser saved and confirmed availability, verified a 12-month NGN lease total, checked price and publication history and created a distinct draft linked to the paused original. Local Flutter analysis and 87 tests passed before the expanded editor interaction test. The additional interaction passed independently after allowing a frame for scrolling. A separate local API 35 run at c91c3e61 stopped during authenticator enrolment after a gateway 503. Hosted frontend web and Android checks succeeded at that revision but the signed process job was cancelled by the subsequent staging update.

121 mappings (120 web and 121 Flutter) leave 1,762 of the 1,883 provisionally required operations unmapped. See the matrix for platform evidence. Native listing tools still need signed device testing. Continue with verified phone sign-in, then pricing versions with owner fees and rules, short-let inventory and the remaining journeys in 21-REMAINING-GAPS.md.

## Staging reconciliation after c3c341c6

The listing editor checkpoint is c3c341c6 merged at 0e4edf58d6eed92d3b2e0710d3f73260303fda2d with c3280257. All 22 desktop and mobile-width Chromium fixture tests passed, including the hidden actor-only states and backwards date validation. The two new Property Manager guide operations require an independent Property Manager session. The regenerated register contains 4,615 distinct declarations, 2,505 other-actor operations and the same 1,883 provisional owner requirements. The original nine contracts still contain 2,071 pairs. Inventory drift passed. The current task is the Windows loopback SMS receiver and a signed phone confirmation and subsequent MFA sign-in. See the previous checkpoint and outstanding gaps for follow-up.

TestOwnestoBrowserRegistrationRealProcess passed the extra phone confirmation and subsequent MFA sign-in in a 125.90 s browser journey with two Next workers and disposable PostgreSQL 18. The service used the SMS adapter and a test-only loopback receiver. No commercial messages were sent.

Production recovery checkpoint based on e4c7c7ecf361d34f1733c65c2c5e690b4e7dd9ed. The subsequent signed TestOwnestoBrowserRegistrationRealProcess passed in 107.88 s, including a verified phone login, MFA, private browser recovery opt-in, an HttpOnly cookie check, no token in the response body, a stale-reference 409, resume after one file, resume after submission, live status and cookie removal on cancellation. Web lint and build, the two additional desktop and mobile-width Chromium recovery fixtures and 4,615-operation drift passed. The previous 22 Chromium fixtures passed at the listing checkpoint. Native phone, iOS identity workflows, final recovery decision and external delivery remain open. Next verify the shared feature directory, then continue remaining workflow and platform verification.

## Connected tool discovery and keyboard navigation

Staging baseline 00aa6631ecc2692398487e9c649127aa49b29041 includes b8ac486e for browser recovery and the signed manager browser prerequisite in the platform suite. The agreement update at 9e19ef42b003fad51b29e36999f2fdd6c7f9317a changed 15 schema rows without changing the operation count. The regenerated matrix and domain contracts passed drift checks. The manager-only actions do not confer new owner permissions.

A shared feature catalogue generates typed destinations for the searchable web dialog and Flutter sheet. Directory pins and recent items are scoped to active membership and filtered against connected tools. Read 11-NAVIGATION-AND-FEATURE-DIRECTORY.md for permitted destinations. Flutter analysis and 88 tests, web typecheck, lint, production build and 28 Chromium fixtures passed. Eight authenticated fixture scans found no automatic WCAG A or AA violations. See 17 and 18 for the limited accessibility and timing evidence.

Open work includes signed Android verification on the new revision, iOS identity workflows, final hosted acceptance, remaining account settings, guided workflows, dashboard analytics, private record search, listing charge schedules, hospitality, contracts and business modules. The 1,762 unmapped provisional requirements and pending platform verification for the 121 mapped operations remain tracked. A pin, a generated schema or a fixture does not establish integration.

### Android and hosted frontend at 9e1be7b04e5519b2be1efee8bdabfa0c33fb2776

TestOwnestoAndroidSignInRealProcess passed on API 35 in 583.30 s locally with disposable PostgreSQL and the signed process gateway. This included registration, authenticator enrolment, restart, passwordless sign-in, identity evidence via native file picker, personal dashboard and guided draft, property claim and decision, four empty owner queues, creation of a listing draft, company onboarding, initial staff role and invitation reads, certificate review, business entry, sign-out, recovery after restart and cancellation. The test uses isolated document processing, notification and review fixtures.

[Hosted frontend](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52732093577) passed contracts, web, Android and iOS. The Android debug APK SHA-256 was f49115869fea58064aeb3f4e91b4edd65412894113eb42fcb314e44627615e07. The simulator archive SHA-256 was 4fc266f10108c9c016e74a4406c445784399676cda62c9363eaa7ef4a6c52073. The iOS image shows the sign-in entry. [Backend](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52732093576) reported four cancelled process suites and a failed aggregate gate. Full backend and Professional Services acceptance are outstanding.

### J08 · personal enquiries

TestOwnestoBrowserRegistrationRealProcess passed in 105.29 s. A controlled Marketplace actor sent an enquiry to a published listing. Production Chromium reached six owner operations through the signed gateway, read the private note from activity, confirmed priority and term, and checked the reported result of closing. The incoming customer was a service fixture. No live provider was used. Flutter analysis and 90 tests passed. Web lint and production build passed. The 28 existing Playwright tests passed, then both new enquiry tests passed on rerun after fixing their workspace selector.

TestOwnestoBrowserRegistrationRealProcess passed in 109.31 s on the updated account-link backend after 992f5819. Signed slot coverage includes the initial list, opening a two-person slot, inspecting the refreshed list and confirming cancellation on the matching listing. This test had no customer booking. Web lint and build, Flutter analysis, 91 Flutter tests and inventory drift passed.

### J31 · consent across applications

The signed production Chromium test passed in 148.17 s on the local backend following 6906f7f6. It fetched an assigned public ID, received an independent Marketplace request, approved the specified terms, read the active link, revoked it, read history and notices, sent and confirmed an email code, requested a link and withdrew it. Four operations remain without signed browser evidence, covering rejection, two kinds of reports and restoration after staff review. Other directions, target apps, linked record consumption and real providers remain unverified.

Flutter analysis and 94 tests passed, including a canonical-session HTTP approval test. The browser build and lint passed. 32 desktop and mobile-width Chromium fixture tests passed. The two consent fixtures also passed after adding an input ID uniqueness assertion. The first signed run found a duplicate field ID in the security forms. Unique generated IDs fixed the label target. The runner redacts form fills on failure.

At d6752efb sqlc 1.31.1 diff passed for all six CI targets and go test -p 2 ./internal/... passed in services/verification-service. Five offline tests passed. See the migration checkpoint for rehearsal status.

### Account-link migration regression

[Backend 52736510044](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52736510044) reported missing sqlc models and an outdated Owner Goose expectation on the second intentional interruption. The model regeneration passed sqlc v1.31.1 diff. The second interruption now requires the exact current Owner chain. Local replay also caught the outdated public table set. The audit requires all seven canonical public tables, rejects extra tables and verifies no contact codes or profile rows were created on import.

PostgreSQL 18 offline.py rehearse --paid-supply passed with 818 imported and 877 restored rows, including the fixture order, invoice, checkout receipt and allocation. The --empty run passed with 371 imported and 410 restored rows. Both runs exercised both intentional failures and reported zero unresolved failures, public access, alias mismatches and unexpected effects. These are isolated rehearsals. Hosted migration, privilege, recovery and sign-in jobs need final revision evidence.

## J08 · viewing appointments

On the isolated local stack, TestOwnestoBrowserRegistrationRealProcess passed in 77.84 s. A Marketplace customer requested a visit. The production web client retrieved the queue and detail through the signed gateway, edited notes, assigned a host, approved, checked the visitor in and recorded completion. Occupant consent, cancellation and rescheduling have browser fixture coverage only. No live communication provider was used. All 34 Chromium fixture tests, web lint, production build, Flutter analysis and 95 Flutter tests passed. A prebuild syntax check now catches invalid signed test scripts before starting the process stack.

Merged f78f2055 and reconciled Professional Services traceability to the actual boot test at line 565. The documents check and generated directory check passed. The new platform suite Android test requires the dedicated ownesto_pm_test AVD and debug APK. Revision 0e40a40a supplies those separately from the owner suite. YAML parsing, bash syntax checks for the process steps and 11 provider evidence tests passed. Hosted device execution remains pending.

The signed production browser journey passed again in 98.89 s with the new market desk migrations from f78f2055 on the merged backend. Both Next workers used one isolated PostgreSQL 18 session store.

## Market desk migration compatibility

Hosted job 163239678137 failed on 681df955 when the pre-market schema was compared with owner migration 45. A separate clean PostgreSQL 18 installation and review of owner 45, business 61 and canonical 12 established the expected catalogue changes. The test now compares the complete changed definitions of 12 owner and 22 business tables including predicates, validity, existing indexes and the viewing constraint. It checks the three new business table definitions and two new functions, rejects other drift and verifies the new data stores are empty. Six offline tests passed including negative controls for invalidated indexes and unintended column changes.

After merging cdce778d, local PostgreSQL 18 paid-supply and empty rehearsals passed. The populated run copied 818 rows and restored 880. The empty run copied 371 and restored 413. Both exercise two interrupted upgrades, import replay and rollback verification. No live payment was initiated. A new hosted run is required.

## Rental applications and offers

On the isolated signed process stack, TestOwnestoBrowserRegistrationRealProcess passed in 86.62 s. The separate Marketplace actor submitted an application before the listing was paused and accepted the offer after it was sent. The owner browser read the queue and detail, started review, approved, drafted and repriced the offer, sent it and read back ACCEPTED. Customer action never used owner authority. No agreement or tenancy was activated in that test.

34 previously existing desktop and mobile Chromium tests passed. Two new review tests initially used an ambiguous label and result matcher. After correction both viewport runs passed in 13.1 s, including status filtering, an advisory screening result, incomplete decline denial and evidence request. A signed evidence download and withdrawal remain unverified. Flutter analysis and 97 tests passed before the new dark and light review widget tests, which then passed separately. Those renders use isolated fixture records.

[Ownesto frontend 52742609766](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52742609766) passed at 681df95559cd9e445d3aba3a62dce5fd3c00a033 including Android, iOS simulator smoke, contracts and web. This build predates rental review. SHA-256 for the downloaded debug APK is 9BAB95852A01AE8B7D34E0E590E210ED2DEEDB06D85F89C7A2592C6B78773A5F. The simulator archive is 3A8E377170CCC6337EBAB479C1902C63587EEBF36907A9AC6C8FB4EA3844161B.

Security job 163247161204 flagged one manager.example parser sample from cdce778d. The revised test generates the invitation field at runtime and checks its exact parsed value. Only that historical fixture fingerprint is recorded. Both parser tests passed. Gitleaks checked the staged change, the manager test directory and 47 commits from the baseline without a finding. Full hosted history scan still required.

Final local rerun after merging 73dae76d and updating the navigation passed. Web lint and production build succeeded. TestOwnestoBrowserRegistrationRealProcess passed in 139.55 s and Flutter analysis and all 99 tests passed. The local browser preview showed a development hydration warning for two body attributes injected by the browser's grammar extension. The isolated browser tests did not report this. No warning suppression was added.
