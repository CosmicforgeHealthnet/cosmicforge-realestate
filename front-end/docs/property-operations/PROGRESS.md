# Implementation progress

Baseline staging revision was `7eafaa28cce5328533fc3c421a0529c92ed7c5f0`. The repository audit and baseline inventory were recorded at `f3c8a25b`. This directory follows the implementation commits on staging.

Milestone 0 has a reproducible route inventory and first-pass repository audit. Milestones 1–3 have client foundations, brand, canonical sign-in, workspace picker, initial dashboards and a web walkthrough. Milestones 4–5 have connected personal property drafting, company property reads, initial listing lifecycle controls and web tenancy and rent readback. Milestone 6 has personal reservation readback. Milestone 7 has initial professional discovery and property-scoped quote requests. Personal maintenance request creation and initial report generation are also connected. Full Phase 1 and Phase 2 acceptance is open.

Local checks include Next.js static checks and production build, browser fixtures, Flutter static analysis and widget tests, an Android debug build with verified APK signature, and targeted service integration tests with an isolated database. The live gateway rehearsal encountered the Notification capture-file limitation on Windows. Device runs and unrelated backend feature parity remain unverified.

Next, run controlled client acceptance on a gateway with supported OTP capture. Cover identity evidence and company verification end to end. Continue with the remaining property, listing and tenancy lifecycles in both clients, then the short-let, professional, procurement, development, finance and organisation milestones. Update the integration rows with the entry route, explicit capability and test evidence as work lands.

[Remaining gaps](21-REMAINING-GAPS.md) · [Test evidence](19-TEST-EVIDENCE.md)
