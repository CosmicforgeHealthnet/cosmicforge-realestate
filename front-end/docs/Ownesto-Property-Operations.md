# Ownesto | Property Operations
## Full web, Android and iOS implementation brief for Codex

29 December 2026 · Phase 2 · Staging reference [7cfdab0e](https://github.com/CosmicforgeHealthnet/cosmicforge-realestate/tree/7cfdab0e0ea5a627316471e1fc87cf18e565e2bf)

**Outcome.** An individual owner, business director or staff member should be able to open Home and answer four questions immediately. What do I own or manage? What changed? What needs me now? Where can I take action? Every authorised area must be reachable from Home, even when it has no records or its widget is hidden.

### Execution instructions

Use this document with Ownesto-API-Coverage.csv, front-end/docs/Ownesto-Frontend-Plan.md and front-end/branding/Ownesto-v2/ in the real estate repository. This is the detailed Phase 2 assignment when commissioned. Preserve the settings-first order. Check actual implementation and test evidence for Phase 1 before relying on it. Close any missing sign-up, settings or session dependencies first. Continue through the full owner workflows once Phase 2 is assigned. A dashboard mock-up is only a design checkpoint.

Inspect the latest staging SHA, repository instructions, current clients, contracts/public/openapi, system-closure and Property Operations handoffs. Preserve work in progress. Extend the existing Next.js and Flutter clients and shared design system. Use one owner sign-in with personal and business workspaces. Keep other account domains separate. No live provider activation, production deployment, real transactions or edits to main.

## 1. Home as the entry point to every feature

**Desktop.** Use a collapsible navigation rail, persistent workspace selector, global search with keyboard shortcut, Create menu, notifications and Help. On a wide screen give the main trend chart about two thirds of the row and reserve the rest for actionable priorities. Place the next 14 days and portfolio table below. Preserve space for readable labels at zoom. Keep workspace and period visible as users drill down.

**Mobile.** Use Home, Portfolio, Tasks, Money and More as the starting navigation. Put search, notifications, a clearly labelled workspace switch and All tools within reach on Home. Show the top urgent action, compact metrics and one full-width interactive chart before secondary sections. Use native sheets, pickers, swipe-safe navigation and accessible explicit controls. Preserve selected tabs and scroll position on return. On tablets expand into a list and detail view when space permits. Never require hover or horizontal swiping to discover critical actions.

**Everywhere.** Every enabled module opens in at most two selections from Home via All tools, excluding sign-in, permission checks and choosing a particular record. Frequent actions can be pinned in one selection. Search must include permitted tools and records, support everyday terms such as “late rent”, “invite staff” and “fix a leak”, and explain no results. Search only authorised data. Do not fetch an entire portfolio for local search. Provide module search even when record search is unavailable.

Maintain a shared feature directory with stable feature ID, label, synonyms, icon, allowed workspaces, capabilities, availability, web and Flutter routes, task shortcuts, guide ID, API references and tests. Generate navigation, search and guide targets from it. CI must detect orphan screens, dead links, duplicate identifiers and enabled modules unreachable from Home. Test actual routing with each role. Hide forbidden actions, enforce authorisation on direct entry and distinguish a provider outage from lack of permission.

### Home content in priority order

1. **Context** — workspace, current portfolio or branch, period, currency, last update and data freshness. Offer 7 days, 30 days, month to date, quarter, year and custom dates where supported. Compare equivalent periods. Show unsupported filters explicitly per widget.
2. **Needs attention** — prioritise safety, expiring obligations, overdue payments, approvals, verification corrections and upcoming appointments. Explain the reason, property, due date, responsible party and next action. Never claim no urgent items while the feed is unavailable.
3. **Portfolio snapshot** — property and unit counts, occupancy, collections, overdue obligations and open work. Show a short definition and drill-down for each. Let users mask money and keep it masked in charts, labels, previews and accessible output.
4. **Explore performance** — selectable trend, breakdown, legend, exact values, accessible table, previous-period comparison and View records. Preserve scope, dates and filters in both directions. A stale chart must show its timestamp.
5. **Upcoming and recent work** — agenda, assignments, recent changes and unfinished drafts. De-duplicate alerts that refer to the same event. Keep approvals separate from informational notices.
6. **All tools and favourites** — group by task, support pinning, reordering, hiding optional widgets and resetting layout. Never hide urgent alerts or the full directory. Persist by person and workspace through supported preferences, otherwise disclose device-only storage.

### Dashboard variants

| User | Default emphasis | First action |
|---|---|---|
| First personal owner | Setup checklist, verification status, no fictional metrics | Add a property or resume a draft |
| Returning landlord | Rent due, arrears, vacancies, renewals, repairs | Open the highest priority obligation |
| Developer or business director | Portfolio comparison, cash position, projects, approval exposure | Inspect a variance or approval |
| Short-let operator | Arrivals, departures, availability, turnover and conflicts | Open today's operations |
| Restricted employee | Assigned work, deadlines and permitted summaries only | Resume assignment |
| Invited member awaiting access | Invitation or membership status and help | Resume the permitted setup step |

Choose defaults from actual permissions and data. Do not create new backend roles. A company with several business lines can switch views without signing in again. Never total personal and company funds together.

## 2. Chart and metric specification

Start with GET /api/v1/owner/dashboard, PUT /api/v1/owner/dashboard/preferences, GET /api/v1/business/dashboards, GET /api/v1/business/revenue/dashboard and GET /api/v1/business/revenue/analytics. Inspect request scopes and returned fields. Use the supported reports, inventory and task operations to fill gaps. Document every missing aggregate, its required fields and data owner. Never extrapolate a portfolio total from one page of records.

| Visual | Calculation and interpretation | Selection opens |
|---|---|---|
| Collections trend, lines or paired bars | Compare scheduled obligations and confirmed collections by period. Separate held, refunded, outstanding and settled amounts. Label cash dates versus obligation dates. | Matching obligations or transaction history |
| Arrears ageing, stacked bars | Unpaid overdue balance by days past due, for example 1–30, 31–60, 61–90, 91+. Apply contract rules for credits and partial payments. | Filtered overdue records and permitted follow-up |
| Occupancy, horizontal bars | Occupied eligible units divided by eligible units on the selected date. For stays use sold nights divided by available nights separately. | Occupied, vacant or excluded units |
| Listing funnel | Distinct leads, viewings, applications or offers and completions in a consistent cohort. Skip conversion percentages if linkage is absent. | Matching leads and next actions |
| Project performance | Show approved budget, committed amounts and actual spend separately. Compare planned and accepted milestones only where supported. | Project, evidence, change orders and approvals |
| Service workload | Open, overdue and completed work by priority and assignment. Use actual due dates for overdue counts. | Work orders filtered by priority or team |
| Short-let calendar | Reservations, nights available, blocked dates, conflicting allocations and arrivals by property-local day. | Calendar and reservation detail |
| Verification and compliance | Counts by evidence state and expiry horizon. Separate person, company, property and document checks. | Correction queue or evidence detail |
| Business comparison | Sort authorised branches, developments or properties on a consistent measure and period. Provide a compact table alternative. | Scoped portfolio summary |
| Cash flow | Show confirmed inflows, outflows and net using one accounting basis and currency. Indicate pending amounts separately. | Statement and reconciliation records |

Prefer server definitions. For every metric record source operation, fields, status inclusion, time zone, date basis, numerator, denominator, rounding, currency, exclusions and reconciliation test. Use integer minor units. No denominator means unavailable. A missing comparison is not zero growth. Keep different currencies separate without an authoritative conversion. Avoid decorative 3D charts and unlabeled axes.

**Acceptance example.** With 8 occupied out of 10 eligible units, Home shows 80%. Selecting occupied returns exactly eight matching records. With ₦1,000,000 due for one cohort and ₦750,000 confirmed against it, ₦250,000 remains before credits. A pending ₦100,000 must not increase confirmed cash. Test partial payments, refunds, duplicate events, timing boundaries and a restricted role. These are isolated test fixtures.

## 3. Guided onboarding and contextual assistance

Build an interactive guide engine shared in behaviour across web and Flutter. Use stable semantic target IDs. Each step declares route, permission, prerequisite, anchor, explanation, real user action, completion event, optional skip and fallback. Keep copy short. Use anchored prompts on desktop and a bottom sheet with a visible highlighted control on phones. Never cover the target or keyboard.

**First eligible visit.** Offer “Show me around”, “Start a task” and “Maybe later” after authentication and required security setup. Explain the current workspace first. A returning user with existing records should tour actual work instead of creating duplicates. A pending member gets the access guide. Skipping optional guidance never skips verification or onboarding obligations.

| Step | Copy shown to the user | Advance when |
|---|---|---|
| Workspace | “You’re in Personal. Tap here to see your companies.” | Selector opened and dismissed or a valid context chosen |
| Attention | “This list shows what needs you today. Open an item to see why.” | Item opened, or empty-state explanation acknowledged |
| Charts | “Choose a period. Tap a bar to see the records behind it.” | Filter applied and detail viewed, or no-data explanation acknowledged |
| First action | “Select Add property to save your first draft.” | Server confirms draft, or user defers without losing progress |
| Find any tool | “Open All tools. Pin a feature you use often.” | A permitted tool is pinned or the step is skipped |
| Help | “Replay this tour or choose a walkthrough from Help.” | Guide completed or dismissed |

**Task guides.** Supply first-use walkthroughs for every major module below. Include examples for registering a property, correcting evidence, listing, inviting a team member, approving a quote, collecting rent, assigning a manager, completing a handover and exporting a statement. Each page has a short purpose, primary action and Help entry. Show progress, Back, Next, Skip, Exit, Resume, Replay and Start over. Pause before irreversible actions. Never submit, publish, authorise payment, disclose evidence or grant access on the user's behalf.

Save only guide ID, version, account/workspace scope, step and status. Reconcile progress with real business state on resume. Use local storage for non-sensitive progress if no sync contract exists. Do not claim cross-device sync without a verified endpoint. Recalculate steps on role changes. Cancel overlays on logout, navigation or workspace switch. Handle absent anchors, permission loss, rotation, reduced motion, keyboard navigation and screen readers. A guide failure must never block use of the app.

## 4. End-to-end workflow register

Each numbered journey needs linked screens, entry from Home where applicable, a guided path, validation, confirmations, a persisted outcome visible after reload, an exception path and a return to the originating context. Implement the whole supported lifecycle on both web and Flutter. Expand this list from the contract inventory before declaring completion.

| ID | Required journey |
|---|---|
| J01 | Register with email, phone and display name. Sign in by email or phone and OTP. Handle resend, expiry, retry limits, MFA, ordered setup, explicit identity attachment choice, recovery evidence, refresh and logout. No passwords. |
| J02 | Discover personal membership, create a company or accept an invitation, resolve missing workspace imports and switch securely. Verify revoked membership, wrong organisation and stale deep links. |
| J03 | Complete profile and applicable identity or company verification. Track corrections and resubmission. Change contact details, notification preferences, privacy and appearance. |
| J04 | Add or import a property, resolve canonical identifiers, invite co-owners, attach evidence, track review, correct rejection, inspect the property passport and manage permitted ownership changes. Preserve ambiguous matches separately. |
| J05 | Navigate portfolio, development, phase, parcel, building, floor, unit, room and facility records as applicable. Maintain inventory, assets and availability. Show validation results for imports and retry only failed items where supported. |
| J06 | Draft listing, upload and scan media, price, preview, publish when eligible, receive enquiries, schedule viewings, handle applications and offers, pause, edit, close or archive. |
| J07 | Generate or review an agreement, collect applicable confirmations, activate tenancy, manage deposits, rent schedules, utilities, service charges, notices, renewals, move-out and final statement. |
| J08 | Configure short-let inventory, rates, restrictions, promotions and availability. Follow hold, reservation, guest communication, arrival, housekeeping, departure, cancellation, refund, review and channel conflict paths. |
| J09 | Track land, sale and commercial opportunities, due diligence, letters of intent, restricted data rooms, milestones, closing, transfer and handover. |
| J10 | Request manager quotes, compare, appoint, define mandate, review performance, fees and reports, approve work and revoke authority. Verify the former delegate loses access. |
| J11 | Request repairs, schedule preventive work, obtain vendor or artisan quotes, assign, procure materials or equipment, inspect evidence, reject or accept work, reconcile invoice and follow up on warranty. |
| J12 | Engage professionals, manage appointments, instructions, proposals, project authorisations, deliverables, reports, changes, defects, aftercare and final handover. Keep personal and company scopes distinct. |
| J13 | Review payer, beneficiary, fees, limits and reference. Separately authorise each project charge. Follow deposits, instalments, partial payments, verified external recording, pending checkout, settlement, refund, dispute, payout and reconciliation where permitted. Work acceptance alone never initiates a charge. |
| J14 | Configure branches, departments, teams, roles, approval policies, spend limits, delegation and representative handover. Test invitation expiry, suspension, removal, denied access and audit trail. |
| J15 | Open messages, appointments, task notifications and support cases from deep links. Route to the correct workspace after authentication. Handle unavailable channels without claiming delivery. |
| J16 | Manage disputes, evidence, statutory dates, risk, insurance, financing, access grants, privacy requests and legal holds within the caller's permissions. Show provider dependencies and current status. |
| J17 | Filter reports, statements, compliance summaries and market insights, export where authorised, verify scope and inspect audit activity. Revoke stale download access after a context change. |
| J18 | Exercise business-specific revenue management, customer relationships, guest segments, loyalty, channel management, service recovery, automation rules and integration settings wherever enabled. Keep deferred AI and Centralized Admin features hidden. |

## 5. Contract coverage and proof

The companion CSV captures **2,071 distinct method/path pairs** from nine OpenAPI files at the reference commit. It inventories declarations. All implementation and test statuses start unverified.

| Contract stem | Operations |
|---|---:|
| property-operations.v1 | 169 |
| property-operations-professional-services | 318 |
| individual-owner-domain | 387 |
| individual-owner | 43 |
| business-operations | 1,114 |
| media | 5 |
| notifications | 5 |
| payments | 28 |
| verification | 2 |

1. Regenerate the inventory at the implementation SHA using an OpenAPI parser. Detect new paths, operation changes, aliases, retired endpoints and additional contracts called by current owner journeys. Preserve historic evidence by stable method and path. Compare actual gateway routing with the published contracts.
2. Assign every row a disposition. Use required UI, required background, compatibility alias, retired, service-only, other actor, or blocked. Cite the canonical alternative or supporting source for each exclusion. A missing UI, inactive provider or difficult test is not a valid omission. Flag discrepancies for resolution.
3. For each applicable operation record actor, scope, journey, web route, Flutter route, named platform tests and redacted gateway evidence. Background calls require an initiating lifecycle event. Exercise real request and response handling through the gateway in an isolated test environment. Generated clients, screenshots, mocked tests and a route listed in code alone cannot prove integration.
4. Never bulk-execute the inventory. Create controlled test accounts and disposable data. Verify denied permissions, validation, duplication, timeout and conflict behaviour as well as successful actions. Keep OTPs, identity documents, secrets and financial details out of reports.
5. Produce separate counts for total classified, required, integrated, verified on each platform, blocked and excluded with reasons. Fail the coverage check on unknown routes, missing evidence or silent contract drift. Report a percentage only with its denominator. Do not claim completion with unresolved required cases.

### Runtime requirements

Use the gateway, separate session and workspace tokens, and origin-access for legacy owner or business operations as the handoff specifies. Clear caches, drafts and pending chart responses on switch. Serialise refresh. Reuse an idempotency key only for the same intent and body. Handle step-up, version conflicts, rate limits and uncertain outcomes safely. Use the existing Media Document, Verification, Notification and Payment services. Respect the configured CosmicForge Pay path. Use sandbox credentials only. Never expose private keys in the app.

Load the shell and priority data first. Defer lower charts, bound concurrency, avoid per-property fan-out and cancel obsolete work. Use supported pagination and refresh on resume or notification. Poll only changing records with backoff and a stop condition. Preserve independent widget errors and safe retry. Measure cold start, time to usable Home, chart interaction, request counts and memory on slow networks and larger portfolios. Report device, data size, p50 and p95 with the benchmark. Optimise measured bottlenecks.

## 6. Review and delivery

- **Milestone A** — verify Phase 1, refresh contract inventory and ship the workspace-aware Home, directory, first-run guide and one real chart-to-record journey as the visual reference.
- **Milestone B** — finish property, listing, tenancy, short-let, sales and delegation journeys. Verify restricted company roles and personal ownership separately.
- **Milestone C** — finish operations, procurement, professional work, finance, enterprise controls and every remaining applicable API. Resolve partial journeys before final review.
- **Milestone D** — run real gateway journeys, regression, accessibility, performance and release builds. Provide the working web preview, Android build, iOS build or specific build blocker, screenshots and recorded walkthroughs. Record exact commit and CI evidence. Continue through all milestones when commissioned.

Test light, dark and system themes, 320–1440 px web layouts, phones, tablets, rotation, 200% text, keyboard, screen readers and reduced motion. Show empty, populated, loading, offline, stale, denied and provider-blocked states. Exercise guide interruption and replay on each platform. Verify no information survives workspace changes in charts, exports, search, guide text, history or cached previews.

Deliver the completed API register, navigation reachability report, feature and permission matrix, guide coverage, chart source dictionary, named test results, defects and unavailable external dependencies. Report the exact platforms actually tested. A simulator result must be identified as such.
