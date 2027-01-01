# Property Manager release assessment

**INTERNAL_BLOCKER_REMAINS**

The applications are under active development on staging. No production deployment or real payments were made. Start revision `ed700c3d193c36700dd87d6d9a4df7debf3a7102`. Resolve the current application revision with `git log -1 --format=%H -- apps/property-manager`. Later unrelated staging pushes do not certify these clients.

## Design review

The [design prototype](PROTOTYPE.md) covers 15 sections, including an offline web build, phone and desktop gallery, Android preview and simulator review. It shares the brand and workflow examples between platforms. Preview actions are local and excluded from live coverage. [iPhone dashboard](evidence/prototype-ios-home.png) · [Android task editor](evidence/prototype-android-create-task.png) · [Responsive web](evidence/prototype-overview-1440.png).

## What has been exercised

The separate web client uses a browser session server. The native Flutter client targets Android and iOS. Both consume the shared gateway, Ownesto ID and the existing payment, media and verification services. The public PM inventory grew from 268 to 290. All 43 internal operations remain excluded from the clients because they require service authentication. The current service has 34 migrations, 17 documented state machines and 22 documented acceptance journeys.

|Measure|Web|Android|iOS|
|---|---:|---:|---:|
|Public operation references|290|290|290|
|Operations observed succeeding through a signed process journey|290|95|86|
|Without that evidence|0|195|204|
|Operations fully verified across all three clients|0|0|0|

These are distinct operation identifiers across runs. A read may return an empty collection. A successful response proves neither every error branch nor the full business outcome. The 290 operations comprise 282 workflow and eight lifecycle entries. [Operation register](API_COVERAGE_MATRIX.csv) · [Web](WEB_COVERAGE.csv) · [Android](ANDROID_COVERAGE.csv) · [iOS](IOS_COVERAGE.csv) · [Backend only](BACKEND_ONLY.csv).

The [delegated register](DELEGATED_ACTION_COVERAGE.csv) classifies all 61 actions. There are 59 partially implemented editors in both clients. Insurance evidence and report submission have dedicated service workflows. The command registry does not offer them as direct commands. No action has complete cross-platform acceptance.

The [screen register](SCREEN_AND_WORKFLOW_REGISTER.md) lists current workflows. [Product journeys](JOURNEY_CHECKPOINT.md) records the first remaining proof for each of the 30 scenarios. All 30 remain open at full three-platform scope. The historical backend suite covered J01–J22 across the original and retry runs. That suite does not establish client acceptance.

## Evidence and limits

- [Professional engagement](evidence/pm-professional-active.png), [appeal upheld](evidence/pm-professional-appeal.png) and [acknowledged safety issue](evidence/pm-professional-safety.png). Signed local Chromium covered P184–P226 in one run. Owner acceptance and professional decisions used separate test actors. Acknowledgement does not establish that the hazard has been removed.
- [Web and Linux Flutter](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/53127328085) passed at 47b0caee. The [contracts job](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/53127327966) identified one missing migration row in the cross-service inventory. The authoritative generator produced it in 841eb3e3.

- [Recovered account](evidence/pm-restored.png) after authorised review, revocation of the prior session and fresh OTP on the replacement contact.
- [Price revision and proration](evidence/pm-price-terms.png) covers new price publication, unchanged term, dual consent and history in the web client.
- [Signed payment receipt](evidence/pm-transfer-confirmed.png) follows independent review and confirmation of one simulated transfer. Native confirmation and reversal cases remain open.
- [Backend changes](BACKEND_CORRECTIONS.md) include source parameters, generated responses, professional proxy binding, authority and mandate checks, scoped dashboard queries, tutorial progress, payout safeguards and inspection validation. The conversation regression passed 116 Go checks and subtests with PostgreSQL. [Closed conversation](evidence/pm-conversation-closed.png). The command privacy regression passed 108 Go tests and subtests with a real PostgreSQL server. See [process evidence](END_TO_END_ACCEPTANCE.md). External delivery, scanning and payment providers are simulated in the process harness.
- [Browser checks](WEB_RESPONSIVE_VERIFICATION.md) include the Vite production build, type checking, lint and twelve fixture cases across Chromium, Firefox and WebKit. [Desktop](evidence/chromium-1440.png) · [Tablet](evidence/chromium-820.png) · [Phone](evidence/chromium-390.png) · [Dark](evidence/chromium-activity-dark.png) · [Guide](evidence/chromium-guided.png) · [Signed offline queue](evidence/business-offline.png) · [Inspection report](evidence/business-report.png) · [Completed staff visit](evidence/pm-supervision.png) · [Agreement review](evidence/pm-terms.png) · [Payout awaiting approval](evidence/pm-finance-signed.png) · [Published listing](evidence/pm-listings.png) · [Screening and decision](evidence/pm-applications.png) · [Appeal outcome](evidence/pm-appeal-overturned.png) · [Equipment release](evidence/pm-equipment-released.png) · [Sale completion](evidence/pm-sale-completed.png) · [Survey acceptance](evidence/pm-survey-report.png) · [Professional quote](evidence/pm-professional-quote.png) · [Guest service](evidence/pm-hotel-service.png) · [Hotel audit](evidence/pm-hotel-audit.png) · [Stay report](evidence/pm-stay.png) · [Approved repair](evidence/pm-artisan-quote.png) · [Repair warranty](evidence/pm-artisan-completed.png) · [Confirmed payment](evidence/pm-artisan-settled.png) · [Completed move-out](evidence/pm-tenancy.png) · [Handover](evidence/pm-handover-signed.png).
- [Native checks](MOBILE_VERIFICATION.md) include 115 Flutter tests and analysis. [Android published practice](evidence/pm-android-practice.png) · [Android signed session](evidence/android-device-home.png) · [iOS published practice](evidence/pm-ios-practice.png) · [iOS saved visit and photo](evidence/pm-ios-photo.png) · [Android saved visit](evidence/pm-android-field.png) · [Android listing change](evidence/pm-android-listing.png) · [iOS simulator launch](evidence/pm-login.png) · [iOS authenticated dashboard](evidence/pm-ios-dashboard.png). The [ff01d371 iOS job](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52876070145/job/163693047440) verified 70 operations. The [Apple Silicon job](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52807613737/job/163460870431) passed at e3a8a99e, including a signed journey through local services. Its [simulator application](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52807613737/artifacts/18265901420) is a debug build.
- [Dashboard](DASHBOARD_METRICS.md) includes task activity over complete UTC days. [Guidance](GUIDED_ONBOARDING.md) follows working controls, with only some steps verified using live state. Ownesto ID request, cancellation, approval and revocation were tested with the browser and a signed Marketplace account. Two Chromium sessions verified guide restore and a stale-write conflict. Shared service linking tests do not establish device receipt of alerts.
- [Security](SECURITY_REVIEW.md), [accessibility](ACCESSIBILITY_REPORT.md) and [performance](PERFORMANCE_REPORT.md) are partial. The browser performance sample was taken locally with fixture data. It cannot certify field performance or WCAG compliance.
- [iOS listing readback](evidence/pm-ios-listing.png) · [Simulator archive](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52827411422/artifacts/18271144989) · [Passing web and native workflow on 06c98718](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52827411422)
- [610d50a6 signed iOS inspection](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52841018441/job/163574408133) · [Simulator archive](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52841018441/artifacts/18277624839) · [Android debug build](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52841018441/artifacts/18278451489)
- [Green PM workflow with authenticated iOS](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52807613737) · [First signed simulator workflow](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52788953684). A green earlier build does not verify subsequent commits.

## Outstanding engineering

Complete the member-specific, financial and delegated paths in the journey register. Verify upstream dynamic responses against the generated clients, close outstanding state, role and permission cases, test post-revocation isolation and reliable offline recovery, complete notification and communication delivery, verify the remaining guide and dashboard requirements, and extend signed native coverage to populated manager and staff workspaces. Run full browser and device accessibility, scale, slow-network and release regressions. Confirm workflow results on the relevant revision.

[External dependencies](EXTERNAL_DEPENDENCIES.md) are tracked separately. Device availability, certificates and live provider credentials do not account for the open internal work. See the [runbook](DEPLOYMENT_RUNBOOK.md) and [chronological checkpoint](PROGRESS.md).

[iOS job at fb541738](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52859362766/job/163636667775) passed 60 signed operation observations through simulated provider boundaries, including profile publication and field recovery. [Simulator build](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/actions/runs/52859362766/artifacts/18286429704). Later changes need separate verification.
