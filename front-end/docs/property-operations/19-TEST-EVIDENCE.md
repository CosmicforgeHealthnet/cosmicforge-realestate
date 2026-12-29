# Test evidence

| Layer | Result |
|---|---|
| Historical owner prototype baseline | 30 web unit tests passed and one existing dashboard accessible-name assertion failed. Prototype code is preserved. |
| Flutter local baseline and new entry | Flutter analysis and 62 tests passed on Windows. The tests include passwordless widgets, contact and notification gateway fixtures and company idempotency at the HTTP boundary. |
| Browser | Production build, type checking and lint passed. 20 Chromium fixture cases passed across desktop and Pixel 7 emulation. They include session restoration, workspace isolation, chart-to-filtered records, listing gating, professional quotes, maintenance, reservation and report readback, and company creation replay with an unchanged idempotency key. |
| Live browser and signed gateway | `TestOwnestoBrowserRegistrationRealProcess` passed using the normal production Next.js entry, disposable backend services, PostgreSQL and SMTP capture. It exercised registration, email OTP, authenticator enrolment, session restoration, company creation and sign-out. The initial execution identified a missing company request key, corrected in both clients. Identity evidence through to the personal dashboard remains open. |
| Service integration | Five targeted Go service cases covering identity, companies/contact changes, recovery, restrictions and professional work passed with isolated PostgreSQL 18. Four gateway routing tests passed. |
| Cross-service process suite | `TestPOJ26CompanyWorkspaceReviewRealProcess` passed. `TestProfessionalUnifiedIdentityRealProcess` passed the workspace and role-isolation subtests. Its last subtest timed out waiting for phone confirmation because the Windows SMTP fallback only captures email. |
| Android | Local ARM64 debug packaging and APK signature verification succeeded. Physical-device or emulator workflow execution remains open. |
| iOS | The macOS Intel runner executed the Flutter tests. Xcode rejected the initial iOS 13 minimum because the existing file picker requires iOS 14. The project now targets iOS 14 and CI requests an iPhone launch and screenshot after the build. Device journeys remain open. |
| Accessibility | No axe-core violations were found in 12 automated scans of public screens. Authenticated coverage and manual assistive-technology testing are open. |

Test fixtures remain isolated from the normal application. The signed gateway exercise used development services and sandbox providers.
