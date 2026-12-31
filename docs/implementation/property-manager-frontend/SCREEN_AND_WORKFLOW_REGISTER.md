# Manager surfaces

Each row names controls available in the responsive React or native Flutter client. The rows do not certify every role, state or permission. Use [the journey checkpoint](JOURNEY_CHECKPOINT.md) for missing end-to-end proofs and the platform CSV files to look up individual operations.

|Area|Web|Flutter|
|---|---|---|
|Access|Register, invitation URL, OTP, recovery, restore, sign out|Registration, invitation link, OTP, recovery and secure session|
|Home|Role-based guide, calendar, task trends, period comparison, layout, performance and earnings|Guided navigation, task history, shortcuts, performance comparison and layout|
|Practice|Verification, scanned files, profile, publication, service area, package and pricing|Profile, case files, capacity, catalogue and publication|
|Company|Branches, teams, roles, invitations, shifts, access grants and succession|Company and branch setup, team, members, shifts, permissions and grants|
|Appointments|Incoming requests, quotes, version review, agreement and amendments|Offers, agreement details, signing, amendments and handover|
|Portfolio|Source selection, search, paged assignments, scope, capabilities, listings, tenancies, offers, land, stays and commercial records|Source offers, authority, property records, management actions and approval proposals|
|Work|Assignment, pinned checklists, optional location, evidence, encrypted offline queue, sync and review|Scheduling, task execution, optional location, camera, encrypted offline visits, review and sync|
|Inbox|Uncertain command receipts, approvals, reconciliation and notifications|Status feeds, approvals, command journal and reconciliation|
|Property services|Maintenance, artisans, suppliers, professional work, evidence, reports and communications|Maintenance, procurement, professional engagement, files and communication participants|
|Custody|Key register, transfer, return, insurance, access and handover|Keys, incidents, access, residual obligations and handover|
|Finance and reports|Fee details, releases, payout readback, statements, reports and supporting files|Obligations, payout requests, beneficiaries, drafts, submission and comments|
|Account|Ownesto ID, links, devices, contact change, privacy, preferences and account closure|Linked accounts, sessions, events, consent, recovery and account lifecycle|

## Delivery notes by increment

The property detail workflow now includes mandate-filtered source records, step-up, selected delegated actions, maintenance quote comparison, approval readback and withdrawal. DELEGATED_ACTION_COVERAGE.csv distinguishes partial editors from open work. Source-specific payloads and approval paths require further testing.

Practice supports verification evidence and submission, area, capacity, package, fixed pricing, publication and pause. The native account view supports identity evidence upload. Visit detail supports online photo capture. Offline evidence remains open.

Account connections present the shared ID, authenticated step-up, request by ID or verified email or phone, explicit permission choices, inbound and outbound decisions, report, restore, revoke, alerts and history. The native entry is under More. No administrative client routes are included.

Web Finance covers obligations, currency-grouped statements, history, readback, additional service requests for active agreements, net and gross earnings, beneficiary registration using existing verified references, payout requests and status. Browser evidence covers settled detail and a simulated payout request only.

Team now covers company creation, membership, invitations, branches, teams and shifts on web and Flutter. Web also includes custom roles, grant and revocation forms and succession. Web consumes invitations in memory and removes the sensitive query. Native accepts pasted HTTPS links. Review the API rows for test status.

A fresh mandate with professionals.appoint opens Professional services in Portfolio. Both platforms provide a service picker with listing recheck, requests, messages, quote refusal, appointments, questions, invoices, evidence history, timeline and report review. Web adds conflict waivers, consent, data room uploads, checked downloads, complaints, escalations and disputes. No owner signature or charge authority is added. Further work includes CF Meet session handoff, typed upstream fields, Flutter parity, integration and failure cases.

Added recovery from the sign-in screen, contact change, devices, privacy requests, preferences, session removal, security events and closure controls. Reports now offers property-specific draft generation, source and period review, regeneration, locked submission, replies and private PDF retrieval. Flutter also exposes the workflow under More. Report PDF availability depends on the background worker and Media.

Portfolio → Manage this property now includes draft listings, nightly pricing, tenancy and commercial renewal offers, notices, maintenance costs, professional visits and file access, sales, guest service, trading day validation, activity and obligation reads. Each is conditional on the scoped registry and available record fields. The Flutter portfolio now includes source records, selected actions and pending receipt recovery. Dedicated reports use P245. See DELEGATED_ACTION_COVERAGE.csv for current partial editor status.

Personal portfolio → Offers and terms uses the individual owner and business projections separately. Review status, spending permissions, agreement reference, activity, offer decisions and live capability checks. A response alone does not authorise work. The web appointment detail can re-read the quote and breakdown and compare scope, version and totals.

Portfolio → Access and incidents covers scoped keys and insurance records. Work → task detail shows evidence and supports secure camera or file evidence, assignment and cancellation where available on web. Inbox → complaints and ratings includes appeal and moderation. Reconciliation decisions require an explicit outcome and explanation. P119 attaches incident evidence independently of delegated source execution.

Work → checklists supports named lists, question types, required flags and new immutable revisions. Portfolio → CF Meet conversations supports creation, history, participant registration, revocation and closure. The service currently returns CF_MEET_NOT_ACTIVATED and does not issue join links.

Service configuration manages service areas, availability, capacity and pricing. Property actions include artisan search and matching, vendor search, material, service and rental offer review, approval requests, dispatch readback, remedies and service feedback. Business mandate details include corrective work intake. Supplier settlement, return and feedback lifecycles still require signed UI verification.

Flutter Portfolio includes appointments with live quote comparison, agreement versions and signing, term amendment proposals, amendment decisions, termination notices, handover cases and checklist decisions, residual work and completion. Fresh mandates support scheduled visit creation with pinned checklist versions. Work supports paginated filters, assignment, blocking, cancellation, review and rework.

Native property actions now include approval proposals, owner review, cancellation and explicit dispatch. Material and rental totals include supplier-quoted tax and any deposit. Dispatch and supplier states are shown separately. Service complaints, review and appeal use the source receipt digest and version.

Flutter Professional Services now includes invitations and conversation consent, engagement disclosure, file scanning and verified report retrieval, charge disputes, complaints and appeals. Provider calls and the full signed workflow are unverified. On both clients, owner stays use the live P246 version and state. Business front desk actions remain excluded by the source.

Portfolio now has signed acceptance for both mandate types through Work and back to Repairs. Viewing edits send paired times, source-specific cancellation reasons and Business prospect references. Browser simulation covers cancellation before dispatch.

Property → Manage this property → Temporary access, Review access or Insurance claims. P290 resolves current source choices by action. Scanned evidence is required before recording a claim. The owner approves access issuance and remains responsible for insurer submission.

Manage this property → Buyer offers or Sales. Managers can recommend accepting, declining or countering a submitted offer and recommend only the next legal stage. The primary owner decides legal changes. This feature does not handle execution, funds or transfer of title.

On an Owner assignment, listing drafts and edits use transaction-specific fields. The publication review displays the available price, billing cycle, deposit, minimum term, furnishing and ready media count. The owner supplies prices and approved media separately.

Viewing and application tools display screening thresholds, automated flags and human assessments separately. Owner decisions use source-allowed transitions, with a reason for declining or a condition for conditional acceptance. Business transitions use APPROVE or REJECT and require a second person for approval. Both clients carry the target version. A fresh approval check on the web retains the open property.

Tenancies show both condition checklist states. An Owner notice uses the active template for the property jurisdiction where required. A separate approval and step-up precede issue. Key return follows inspection. Approval for final completion includes the reviewed availability choice. Business termination and end-of-tenancy forms attach scanned evidence from the existing upload service.
