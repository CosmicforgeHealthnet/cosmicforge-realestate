# Current client surfaces

| Area | Web | Flutter |
| --- | --- | --- |
| Access | Register, staff token, OTP, restore, sign out | Register, staff token, OTP, restore, sign out |
| Home | Schedule, workload, states, alerts, financial and performance summaries | Operational counts, shortcuts |
| Practice and team | Profile draft, verification cases, company creation, members and shifts | Verification status |
| Appointments | Requests, responses, version review, agreement consent, amendments, termination and handover | Open |
| Portfolio | Filter, detail, source refresh, property tasks, scheduling | List, expand, refresh |
| Work | Task transitions, inspection answers and review | Download, start, inspection observations and sync |
| Inbox | Commands, approval and reconciliation records, notifications | Selected inbox feeds |
| Finance and reports | Record lists | Open |
| Account | Sessions, preferences and security controls | Session list |

Each entry describes a surface. Full lifecycle tests remain required. See the platform CSV files for missing calls and the delegated registry for missing editors.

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
