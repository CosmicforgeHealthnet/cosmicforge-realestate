# Acceptance evidence

[Structured test outcomes](evidence/local-go-tests.json) retain the failing first results and reruns. This file contains test names, durations and outcomes only.

| Run | Scope | Result |
| --- | --- | --- |
| pm-current | Consolidated Property Operations and PM process harness in Windows with isolated PostgreSQL, local services and simulated providers. Race detector off. | 22 of 24 top-level TestPMJ tests passed. The owner mandate and business OTP waits timed out. |
| pm-rerun | The two failing process tests with a separate database | 2 passed. All J01–J22 represented across both runs. No single clean full run proved. |
| pm-real | Production web bundle with Chromium, real signed gateway, local account and captured test delivery | Registration, OTP, dashboard, saved guide choice, reload and logout passed. |
| pm-inspect | PM and gateway Go packages after the checklist readback change | 92 passed, zero skips or failures. |

The process run preceded the later handover and inspection changes. Provider delivery, money movement and real devices are not represented. Local Playwright fixture tests cover passwordless sign-in, guide choice, Home layout, task detail, inspection decisions, signed terms consent and logout. Native tests exercise the widget route and queue in isolation.

All 30 requested end-to-end scenarios remain open at full three-platform scope. REQUIREMENTS_REGISTER.md lists the journey families. The next signed browser proof should extend registration through the scanned verification evidence and published catalogue used in tests/e2e/pm_registration_journey_test.go.

The later pm-commands run repeated all 92 Go checks. A local three-browser fixture drops the first maintenance reply and verifies that the retry recovers an existing command, shows uncertainty, waits for committed readback and sends exactly one command. This fixture uses ports 4312 and 4313. The earlier CI configuration used a port rejected by Node fetch.

pm-after passed five selected signed process tests. pm-publish passed Chromium registration through OTP, guide skip and restoration, test PDF upload, scan and verification readback, profile, territory, capacity, package and price publication, public profile publication, pause and sign-out. The disposable gateway stack uses provider substitutes. This supersedes the earlier next-test note. Browser fixtures also passed in three engines. No firm verification or real provider acceptance is implied.

pm-signedlinks passed the full local publication test, Ownesto ID, a link request to a second test user, cancellation, history and notices. Marketplace saw a cancelled request and no active link. pm-links originally failed because the Windows non-browser test had no local SMS receiver. The fixture now uses the same local Termii adapter as the browser harness.

pm-smslinks passed TestAccountLinksAcrossServices and its eight subtests in a disposable five-product stack after the Windows receiver fix. Includes Ownesto ID and explicit consent, privacy, matching email refusal, different email and phone proof, competing requests and expiry, deferred alert delivery, suspension with investigation and revocation. These are service tests with local delivery receivers. Only request and cancellation were exercised in the signed PM browser.

pm-availability passed 103 Go test and subtest records across PM and gateway, including availability and unreleased fee coverage. pm-payout repeated the fee collection journey and client definition checks with stale approval terms. A Playwright payment fixture drops a payout response and checks that the original idempotency key and approved values survive retry. No provider or real-money acceptance is implied.

pm-company2 passed using two isolated Chromium sessions, real local gateway and services, test delivery and verification providers. Representative registration, new company, separate guide progress, KYB with scanned evidence, branch, team, OTP step-up, invite, staff registration, acceptance and restricted workspace were exercised. Removing the inspector blocked their next workspace refresh. This does not prove a delegated action from an assigned property. The earlier pm-company timeout was a browser selector error after branch creation.

pm-both passed both independent publication/link cancellation and separate company/employee sessions with local process services, 306s. pm-pro-regression passed 103 package test/subtest records. The three Playwright engines used a local fixture for offering version conflicts, request authority omission, upload completion, scan before attachment and refusal of a foreign download origin. Fixture screenshots are for visual review.

pm-access failed because the new preference check waited for a Practice heading while already on Settings. Corrected the harness and reran pm-access2 against real disposable services. Independent onboarding, publication, Ownesto link/cancel, email quiet hours across reload and recovery through scanned uploads, review submission, status after reload and cancellation passed. Local mail capture and test identity processes, no actual human approval or production delivery. pm-auth-regression passed 103 Go test/subtest records. pm-report exercised the new report restrictions in PostgreSQL. Web report lifecycle from draft to locked submission and reply used browser fixtures.

The three browser fixtures verify the tenancy renewal target, exact minor-unit conversion, approval readback and cancelling the subsequent command. See evidence/chromium-renewal.png. No live lease changed. Flutter tests simulate an empty 503 response, restart, original-key readback, mismatched actor, property and source, and uncertain state. The live PG tests in pm-history also check paired selectors and actor history filtering. None of these substitutes for a signed source journey.

Browser fixture in each engine now accepts an offered owner mandate using the displayed version and reopens it to verify the response and absence of an accept button. This does not certify owner activation through a live gateway.

The custody fixture covers the current property only, returns a card at version 7, reads back RETURNED and verifies the repeated action is absent in all browser engines. PM integration tests with PostgreSQL reject invalid custody changes. Device capture and signed live key transfer are still outstanding.

pm-scanned passed TestPropertyManagerBrowserRealProcess after the media change. Local signed service evidence is distinct from camera and offline fixtures.

Web fixtures publish a revised template from the displayed base revision, open a property communication context and verify the absence of a join link. The PostgreSQL integration tests exercise duplicate, invalid and revoked participant access and a stale checklist revision. No live CF Meet session was created.

pm-catalogue2 completed registration, configured service capacity and fixed pricing, previewed a new version, published, checked public listings, packages and availability and paused publication. External adapters are local doubles. pm-procurement ran four PostgreSQL-backed supply, revocation, provider matching and mandate tests. All three browser engines separately checked the fixture purchase approval at NGN 1,763.23 including tax and zero command dispatch before approval.

Three browser fixtures disconnected during an inspection, queued an observation, lost the sync response, retried with the identical client operation ID and showed a reconciliation receipt. Separate PostgreSQL tests covered changed versions, existing observations, invalid outcomes, successful replay and revocation. No end-to-end browser-to-real-task claim.

Android pm-android-review2 passed new account OTP, registration guide verification, deferral and session restart, empty performance and task surfaces, logout and signed-out restart. Local test integrations, no live SMS or email. The reservation fixture checks options available for a confirmed stay in three browser engines. No booking was dispatched.

pm-liveview passed TestPropertyManagerBrowserRealProcess with CF_E2E_PM_SUITE=signed-browser.mjs (139.47 s test body, external provider doubles). Real Chromium and gateway registration now include P288 and P289. It saved the reordered compact layout without workload, reloaded and verified the display, reset the defaults, then completed the profile, linking, preferences and identity recovery regression.

The Owner journey passed in pm-ownervisit and pm-visits. The Business setup in pm-visits was refused for an invalid read grant. With the valid write grant alone, pm-businessvisit passed in 259s. Both journeys use Chromium, the browser session server, gateway, service processes and PostgreSQL. The harness provisions approved source offers. A manager accepts, creates a checklist and field task, completes it, submits evidence, then opens a repair and checks the COMMITTED receipt and live source list. This stops short of supervisor approval and repair fulfilment. See evidence/pm-inspection-signed.png and evidence/pm-business-inspection.png.

The repair comparison browser simulation covered three engines, one eligible platform quote, blocked alternatives and declining the assignment confirmation. Six Playwright tests passed. The separate Owner PostgreSQL test confirms a successful assignment and the exact approval record. No live frontend approval is claimed.

pm-bizorders passed against signed gateway and PostgreSQL, including loading Work orders separately from Maintenance. No populated Business quote acceptance or fulfilment was tested. pm-workorders passed five focused tests, including wrong source and record kind. Flutter analysis, 47 tests, web build, lint and six browser simulations passed.

The six browser simulations passed across Chromium, WebKit and Firefox with the sale-linked visit readback, grant scope and expiry, closed-room controls hidden, and cancelling a replacement before dispatch.

pm-grantowner2 passed with a fresh owner login after the eight-day clock jump. pm-approval-recover passed with an outage covering all automatic transport retries, matching body and key after recovery, wrong source approval ID, unavailable source and used approval readback. These focused tests exercise real local PostgreSQL. PM source responses were simulated in the recovery test.

pm-budget2 and pm-charge passed on the updated service budget base. The source excluded drafts, denied unauthorised reads and rejected mismatched approvals. The PM test used a source double. Web build, lint and six browser simulations passed, including leaving the request without dispatch.

pm-hotel2 used a real Business service harness and database, signed PM calls, confirmed reservation and active manager. Readiness without step-up was rejected, dirty to clean to inspected succeeded, a stale version failed and the current version assigned the room. Options no longer included this slot. pm-hotelread covered PM access denial and scoped forwarding with a Business double. Targeted Playwright simulations passed on Chromium, Firefox and WebKit.

pm-controls3 exercised the signed Owner receiver. The grant remained REQUESTED, a stale version failed and the current version revoked it. Neither receipt exposed the guest. The access fixture checked a contractor window beyond 14 days and compromise options. No physical lock, insurance settlement or end-to-end client claim was tested.

pm-keys2 completed a transfer through PM with a source double after missing approval and wrong-version refusals. The second key and replay were denied. The recipient could see the key and an out-of-scope former recorder could not. No signed client transfer or physical handover was executed.

pm-sales and pm-salespm exercised the Owner receiver and PM proxy separately. Wrong approval amount, changed offer version, unapproved and repeated dispatch were rejected. A valid approved counter recommendation left the original SUBMITTED offer and sale versions unchanged. Nine Playwright tests and 54 Flutter tests passed. No sale executed.

pm-controls-live ran in 113 seconds. A real Chromium session signed in by captured local OTP and accepted the Owner mandate. It paused an existing listing and read PAUSED back in the browser and directly from Owner. It read sales and controls, recorded and returned a physical-key reference, logged a water incident, planned an inspection, submitted observations and opened a completed-day task filter. The service checked one maintenance request and EVIDENCE_SUBMITTED. No actual guest access, claimant payout, insurance evidence or approved inspection is implied.

[Product journey checkpoint](JOURNEY_CHECKPOINT.md) separates the 30 acceptance scenarios from the backend suite. The Android pm-native2 journey used the Go integration stack with simulated third-party delivery, an emulator and the native secure storage plugin.

pm-offline-confirm passed TestPropertyManagerBusinessBrowserRealProcess. Chromium queued the checklist while offline and confirmed exactly one P147 request on reconnect. After the local copy was removed the P076 result contained the original observation. The task editor matched. The test attached a PNG through Media, verified the photo and submitted the inspection. Storage and external delivery were simulated. See evidence/business-offline.png. pm-offline-real, pm-offline-file and pm-offline-check stopped on ambiguous page locators, retained as failures.

pm-offline-final passed both signed visits on the same invocation in 278 seconds including builds. Owner entry was online. Business entered an offline checklist, verified the persisted answer, attached scanned evidence and displayed the attachment once. Both finished at EVIDENCE_SUBMITTED. pm-native4 passed the signed registration-to-logout device test in 412 seconds including builds.

[Signed Business inspection report](evidence/business-report.png) from pm-report-pdf. Chromium observed P239–P245 successfully including comment, regeneration, submission and P243 after a 409 pending result. The downloaded PDF included the digest and an EOF marker. The service worker, PostgreSQL and Media ran locally with provider doubles. The separate pm-pdf-brand regression checked the Ownesto header and terminal failure after the signed run.

[Fee readback](evidence/pm-finance-signed.png) · [Completed handover](evidence/pm-handover-signed.png). TestPropertyManagerFinanceBrowserRealProcess used the existing J15 local services, verified the synthetic owner payment, commission and release, and terminated the agreement. Chromium authenticated as the manager and reviewed the period, wallet, destination and earnings. P073 confirmed NGN 45,000 released on NGN 50,000 gross. P165 created one request. Reload and a second signed gateway read both showed PENDING_APPROVAL. The manager resolved all four P111 items and P110 completed the handover. This is a provider-double run. The screenshot precedes the follow-up reason label and pagination changes.

pm-sharing4 passed in 391 seconds. The PM browser cancelled an outbound request. A separate signed Marketplace account checked cancellation and requested limited sharing by ID. The browser displayed the verified-status scope, verified the counterpart ID, and approved. Marketplace checked active state and later confirmed revocation in its own history. In a separate company, a representative scheduled a shift for the invited field inspector, read it back, then removed the employee. The employee’s open workspace detected the removal without a click. This is local process evidence using synthetic subjects and test delivery.

The local Chromium test TestPropertyManagerAppointmentBrowserRealProcess signed in, reviewed the owner quote, accepted the requested appointment and reviewed the agreement before explicit consent. The manager receipt matched the version digest. The agreement remained pending until a distinct owner accepted and the live service reported ACTIVE. The pm-finance-check run also passed J02 and the signed finance and handover journey. The subsequent pm-agreement-money2 run verified the formatted per-unit equation and total. No legal electronic signature provider was exercised.

pm-staff-visit5 passed TestPropertyManagerStaffBrowserRealProcess. The harness created an approved firm and owner appointment through the real service stack. A separate supervisor and inspector signed in via Chromium. The supervisor verified a security code, granted inspection access, created a checklist and assigned the task. The inspector went from zero properties to one and could not review their own work. The supervisor returned it for changes. The inspector saw the note, edited the original answer and resubmitted. The supervisor verified the corrected time and approved. Both clients read Completed and the service confirmed separate assignee and reviewer identities. Earlier runs caught a missing challenge in the script, the normal challenge cooldown, a control selector problem and a port collision during concurrent local process tests.

pm-signed-history reopened a committed maintenance request from the workspace-filtered inbox, confirmed the original receipt through P060 and checked the owner record. The original-key retry and lost-response checks remain separate database and browser tests. Flutter history fixtures cover an out-of-scope item and reading an uncertain action on page two without submitting a new action.
