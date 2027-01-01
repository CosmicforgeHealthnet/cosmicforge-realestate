# Screen register

| Screen | Web | Flutter normal entry |
|---|---|---|
| Welcome, sign-in, registration, code, MFA and required setup | Account entry | Passwordless entry |
| Device preferences | Settings | Settings |
| Contact changes and notifications | Settings | Account settings |
| Personal identity review | Settings | Open |
| Lost-contact recovery | Sign-in recovery | Open |
| Personal and company picker, company creation and invitation acceptance | Workspace picker | Workspace picker |
| Personal and company aggregate overview | Workspace Overview | Limited retained overview |
| Personal property list and draft creation | Portfolio | My properties |
| Canonical company property records | Portfolio | Properties with retained inventory view |
| Personal listing drafts and lifecycle controls | Listings | Open |
| Personal tenancy details and rent obligations | Tenancies | Open |
| Professional discovery and quote requests | Professionals, personal and company | Open |
| Maintenance reporting and short-let reservation readback | Maintenance and Short lets | Open |
| Portfolio report, queued PDF generation and authorised link | Reports | Open |
| Workspace tour and replay | Overview and Help | Open |

Web currently uses a single route with in-page navigation. Full deep-link and screen-state restoration are remaining work.

## Evidence review

The workspace chooser and settings open identity review on Flutter. Personal property details on both clients open ownership evidence and case history. File transfer and media completion are separate actions from identity submission or attachment. An attached property document needs a separate claim submission. The service supplies status and correction reasons.

Settings on both clients now includes Previous company identity. The flow requests current proof, company email verification, explicit consent and the methods returned for company MFA. Personal home includes a layout editor and a guided first draft.

## Company setup and team

Verify company opens the registration editor, incorporation certificate upload, evidence status and review controls. Set up initial team opens employees, role templates and pending invitations. After activation the representative can open Team and access from Home. Inviting an employee requires selecting grants and a reason. Revocation has a separate confirmation.

## Property records and operations

Personal portfolio → Property details opens year built, room counts, area and description, a versioned editor, history, archive confirmation and Buildings and units. A unit can be attached to a chosen parent, edited or retired. Address, authority and ownership changes are separate from profile edits. The service supplies history cursors and currently returns the full unit set.

Listings opens filtered records and transaction-specific draft editing. Price and preview are separate steps. Publish is offered only after a publishable preview and allowed transition. Tenancies opens obligations with individual paid and refunded amounts. Reservations shows planned and actual arrivals. Maintenance opens property-scoped requests. Professionals uses the selected personal or business bearer and canonical property reference. Reports provides dates, balances by currency, export, status and access to a ready PDF. Company performance asks for the property and period before reading aggregate data.

Personal listing editor on both clients includes scanned property photographs, captions, selection, cover, unlink and versioned save. The professional request flow includes origin property registration and canonical readback.

Personal listing tools include availability dates and notes, freshness confirmation, customer cost by lease term or stay dates, published snapshots, price history and same-property draft copy. Flutter exposes these under Availability, cost and history.

The recovery proof page offers an opt-in to resume. Sign-in → lost contact → Resume recovery rechecks the server status and restores acknowledged evidence types. Forget on this browser discards saved access without submitting or cancelling the case.

All tools is a web dialog or Flutter sheet on Home. Search by task or module, open one of the eligible destinations, pin or unpin it and revisit recent tools. See 11-NAVIGATION-AND-FEATURE-DIRECTORY.md for visibility rules.

### Personal workspace · Enquiries

From Home or All tools, filter customer enquiries by stage, paginate, open a lead, review listing and property references and read the activity trail. Follow-up editing takes a private note, priority and a local date and time. Acknowledgement, qualification and closure are available for the transitions returned by the service. Close explicitly with a reason. Refresh an outdated record before trying again. The browser implementation is in components/enquiries.tsx and the Flutter screen is in owner_operations.dart and inquiry_controls.dart.

Personal listing editor → Viewing slots. Published and paused listings support upcoming slots, capacity and booking counts, host type, format, local start and end, optional notes, refresh and confirmed cancellation with a selected reason. Cancelling includes all bookings.

Settings → Manage linked accounts includes Ownesto ID, linked and ended accounts, incoming and outgoing requests, consent history, notices, contact codes, scoped requests, decision confirmation and recent authentication. Web uses linked-accounts.tsx and linked-data.ts. Flutter uses linked_accounts.dart and account_link_gateway.dart.

Personal Home → Viewings. The schedule shows server-filtered appointment requests and statuses with previous and next cursor navigation. Details include host, time, listing, occupant consent, customer response, CF Meet status, private notes and recorded attendance. The host can confirm, change host, request a new time, cancel with a reason, check in a visitor or record the outcome when eligible.

Personal Home → Applications. The paginated queue opens participant details, current screening criteria, granted evidence, appeal and decision history. A decision needs explicit confirmation. Approved and conditional applications can receive a draft offer with versioned repricing, cost review, separate send confirmation, withdrawal and status refresh.

### J08 · Personal agreements

From Agreements, filter the queue by lifecycle status or start a direct agreement from a property. Open the saved version for rent cycle, collection, deposit, optional fees, conditions, commercial responsibilities, parties, document references and history. Edits use the current draft version. During review, reopen before changing terms or requesting signatures. Signing shows outstanding confirmations per party. Activation requires a separate confirmation and successful server response. Effective agreements show their tenancy reference. Cancellation needs a reason and explicit consent.

### Personal tenancy lifecycle

Tenancies → Open tenancy shows possession, access inventory, rent history and decisions. Active tenancies add arrival inspection, renewals and move-out. Starting departure unlocks the departure inspection. Issued and returned quantities are separate. Ended records retain inspection history. Web components live in `tenancies.tsx` and `tenancy-actions.tsx`. Flutter uses `owner_operations.dart` and `tenancy_controls.dart`.

### Deposit and notice records

Personal → Tenancies → Deposit shows platform funding, held amounts, release status and dispute details. After move-out inspection it supports either a full return proposal or up to 50 itemised deductions with scanned proof. Notices shows the effective date, delivery status and tenant response, plus a separate draft, issue and service process.

Property claims opens My claims, Shared purchases and Sold properties. Open a claim for its timeline, evidence and available decisions. Start from the shared purchase, attach evidence and submit for review. A review does not certify title.

Tenancies → Property policy displays the jurisdiction, source of rules, deposit response and release windows. Payment history → Review late fee checks overdue rent against effective terms and the periodic rent cap.

Personal property details → Utilities lists account responsibility, masked references and allocation versions. Create or edit an account, choose the whole property or a unit, maintain rules, enter readings or corrections, and record or review bills.

Property details → Service charges. List budgets, inspect lines, edit a draft, approve, record items and close. Corrections link to the original item and keep it visible. Evidence is required for actual and paid entries.

### Personal maintenance request

Open Maintenance → a request. Assess responsibility and budget, choose sourcing, record a written quote, compare providers, offer a tenant split or review a decision. A work order shows events, invoices, changes, asset history, completion review, external evidence and warranty follow-up as available. Web `repair-desk.tsx`, Flutter `repair_controls.dart`.

Personal property detail → Assets and servicing contains Asset register, Preventive schedules and Inspection reports. Add or edit equipment on the property or a unit, link a recurring maintenance task, pause or retire the schedule, and acknowledge or close eligible site reports. Components are `facilities.tsx` and `facilities.dart`.

### Short-let hosting

Listings → Short let → Stay rules, Nightly rates and Stay calendar. Short lets → Reservation details → Stay decision, Extensions, Turnover and Damage claims. Flutter uses Reservations and the same actions. Dates on the stay use property days. Turnover appointments use device time converted to an instant. Changes require an explicit review. Guest approval, payment, refunds and claim awards are distinct service states.

### Professional request review

Professionals → My quote requests → Review request. See property, scope, clarification history, the current disclosure, fee components, assumptions, reliance, deliverables, exclusions, validity dates, cancellation and no-show terms. Review one exact quote before signing or declining it. A pending mandate remains separate from an active engagement and from any payment.

### Professional mandates

Professionals → Mandates → Open mandate. Both apps show current status, client and professional acceptance, service dates, fee, separate expense limit, team, prior changes and any reason for ending. The user can answer an exact proposal or end a pending, active or paused mandate with a reason.

Professionals / Professional guides and web Help launch task guidance directly on the existing quote, request and mandate views. Flutter uses a persistent lower panel above navigation and hides it during keyboard entry.

Professionals → Mandates → Safety warnings, Work approvals or Questions. Each view loads one page of this mandate’s records with cursor navigation, refresh and return. The client can read safety advice, confirm receipt, inspect decision details, approve or decline work, ask a question and answer an open provider question.

Professionals → Mandates → Invoices opens itemised professional invoices with included tax, original total and charges. Review one charge to inspect collection state, dispute, consent, respond to a receipt or refresh an existing collection. Company review checks the independent request against this charge.

My authority · Company role, active direct grants and limits, filtered queue, operation details, policy stages, evidence and decision history. Requesters can submit or cancel eligible drafts and cancel pending requests. Other reviewers can record an independent decision.

Professionals → Delivered reports · list by revision, signed content, methodology, assumptions, findings, reliance limits, signatures, validity, questions, restricted attachments and receipt.

Professionals → Mandates → Documents · requested evidence, shared versions, correction reasons, restricted download, multipart upload, scan confirmation and separate sharing.

J12 · File handover. Choose an active successor, select documents and delivered reports, review and submit the transfer.

J12/J23 · Professionals now has a paged complaint register and accepted mandates have service feedback. Ended work supports five scores, private comments by default, replacement reviews, withdrawal and objections.

Professional appointments and Work timeline · Time confirmation, optional site access, cancellation, property/project selection and recent events by mandate.

J20/J21 · My authority → Company structure. Regions, branches, departments and teams each support a paged status filter, details, creation and versioned editing. Start a child record on its active parent. Branches may also be created at company level.

J20/J21 · My authority → Staff handovers. Filter employees by state, inspect roles and scope, grants, expiry, financial limits and the latest handover. Choose an active successor, acknowledge receipt, complete a handover, suspend or end membership.

Settings → Account verification history → Review check. Settings → Account security → Active sessions, Sign-in devices, Security activity or Sign-in methods. Notification preferences → Manage push devices on web, or Settings → Push devices on mobile. Separate confirmation is required for each access change.

Customer inbox in web and Flutter contains a paged property selector, conversation register, thread with older messages, attachments, contact exchange and call requests, customer reviews and a workspace-wide tenant works register. Review and permission decisions require explicit confirmation. The service caps each register at 200. Neither client derives portfolio totals from these pages.

Property passports on web and Flutter offers a scoped property list, records, report offers and signed content, timed access and revocation, legal review with scanned evidence, and risk cases with responses and appeals. Professionals → Report consent covers the commissioning party’s separate decisions and withdrawal.

Construction projects on Home and All tools supports scoped site selection, direct authority lookup, project proposal, optional design references, spending ceiling approval and revocation, inspector-reviewed schedule with variations, rental deposits, taxes and invoice requirements. Web and Flutter retain the decision key for an unchanged retry.

Construction projects → Review handover, or Find handover by reference for history. Inspect the independent finding, supply reconciliation, material consumption, workmanship coverage and equipment returns. Request a before or after photograph for a trade line. Confirm acceptance separately. Open defects, report a defect, or link separate cleaning and preventive maintenance records.

Construction projects → Open project → Project payments. Personal and company users can inspect payable references, preview a charge, separately authorise it and follow checkout or an external receipt through allocation, release and refund lookup. Retain the charge reference to resume.

Orders and suppliers → choose property → Order history or Find suppliers. Materials, artisans, equipment and vendors across both contexts, with conditionally available wholesale, rental, service, return and warranty ledgers in companies. Refresh an order, read supplier delivery, remaining quantity, quote, invoice or payment, and submit a decision against the exact revision.

Orders and suppliers → order detail → manager handover or Manage visit → access, evidence and work decisions → case and review history on web and Flutter.

Orders and suppliers → Requests for quotes. Web and Flutter support composing up to ten lines for ten supplier workspaces, asset replacement, region and closing dates, optional brand and grade constraints, company budget lines, reference lookup and company pagination. An authorised user can confirm publication, check offers and select one for a pending purchase.

My authority → Approval policies on web and Flutter. Open a version, inspect the scope, effective period, channel, requester role, threshold and required approvers. Create a policy, issue a new revision or change activation status. The list is server filtered and paginated.

Orders and suppliers → Request independent company approval. Check the applicable policy, inspect approver counts and required permissions and send the request. Track it in My authority before making a separate supplier decision.

Settings → Owner profile on web and Flutter lets an individual edit their personal record, review account eligibility and manage additional contacts. Personal contact information remains separate from sign-in methods, company settings and device appearance.

Personal → Sales. The register supports stage filters and cursor navigation. Open an active property sale with a currency, optional price, unit and listing. Review the sale’s price, offers, outstanding checks, closing milestones and final state. Owners can add or revise due diligence and separately confirm dispute, resume, cancellation or failure.

Personal → Sales → Sale data room. Check for an existing room, explicitly open it, attach scanned files by category, issue time-limited access and revoke access or remove files.

Personal → Sales → Offers and closing checklist. Accept, counter or decline a current buyer offer, review required milestones, record clean evidence, add conditions or waive non-payment items, advance one stage and request transfer of a completed whole-property sale.

Personal → Ownership transfers. Received invitations, active property selection, pending transfers, case detail, recipient acceptance, private evidence selection, submission and cancellation.

Personal → Co-ownership and consent. Verified email role invitations, decisions, paged property list, parties, mandate and authority documents, share and delegation selection, removal, consent history, request and immutable decisions.

Settings → Privacy on both clients shows personal owner consents, expiry, a versioned notice, withdrawal, request list, submission, review, requester verification and linked export status.

Personal → Disputes on both clients includes status filtering, new cases across 15 supported target types, reviewer questions, private evidence history, additional information, withdrawal and decision details. Property selection is paged. Other record types use exact source references, and the account target is resolved on the server.

Personal → Property managers lists assignments and activity with cursor navigation, immutable permission history, proposal and decision registers by property, terms, spending limits and status actions.

J11 · Property managers → Find a manager on web and Flutter. Search by service, category, location, language, capacity or starting price. Open a published profile, capacity and prices, choose a property and optional units, review service extras, lock a quote, consent to the appointment or track and cancel by reference.

Personal → Property managers → Find a manager → Management agreements. Open by reference or appointment, inspect current terms, capabilities and pricing, sign, propose changes, compare amendment terms and proration, accept, decline or end the mandate on web and Flutter.

Personal → Property managers → Choose property → Manager reports, with evidence, history, PDF access, acknowledgement and escalation. Assignment details include public rating and complaint submission. Management agreements → Review management fees opens invoice details, approval, disputes, payment authorisation and checkout status.

Customer inbox → Customer records opens one property's access passes, deal documents, financing status and remedies. A pass has its own lifecycle and history. Sharing requires a reviewed deal reference and scanned file. Withdrawal is a separate confirmation.

Property passports → Records → Construction now shows handed-over units, warranties and papers. Opening a document rechecks the current passport. The web client presents an expiring access link and Flutter checks content before saving. Manager appointment and report screens support in-context guides.

Business Portfolio → Property details offers summary, hierarchy, unit, room, room type and facility views. Search by name or code and filter by state or branch. Personal Property passports → Registered property records includes authority history, property events, parcels, units, assets, utility accounts, meter readings, bills, observations and preventive schedules. Native property details now exposes the existing verified registration action.

Customer inbox → Guest requests for a registered company property. The waiting list prioritises urgent requests. All requests includes guest withdrawals and resolved issues. Open a row for reservation, request details, last reply and outcome, then explicitly acknowledge, resolve or decline. Reload to reconcile an interrupted response.

Professionals → Property and sale advice lists recent personal appointments and filters by state. From a directory service with named practitioners, select a practitioner, registered property or sale, scope, purpose, currency and optional due date. In the detail view review the quote, licence reference, conflict, fee basis, report and findings. Choose categories and duration for sale access. Grant and revoke are distinct actions.

### Company advice and diligence

On web and Flutter, open Professionals, choose Company advice and diligence and select a registered company property. The appointment record opens its access grants and findings. Data rooms and transaction conditions have separate status filters and pages. Start a request from a directory service with a current practitioner.

J12/J21 · Company advice → Appointment → Document access → Grant document access → Request a new approval. Select the access level, room and expiry. Check the current policy and confirm a second time to send. Pending requests show the reference and decision deadline. Granting access still requires independent approval and step-up.

### Company offers · web and Flutter

Open All tools → Company offers. Choose Properties, Land parcels or Developments, then select an authorised site. Search company parcel or development inventory by name or code. Page through offers and filter by state. New offer captures the purpose, unit where applicable, currency and charges, public description, country, region, type, area, media references and terms. Review shows price, frequency, references, public information, status and history. Submit for review allows changes to presentation fields. Publication is independent and requires step-up. Return, pause, resume, withdrawal and completion depend on the current state and authority.

Company inventory → Sites and spaces provides company-scoped search by name or code, state filter, paging, record detail, parent references, history, branch selection, draft placement and versioned name/code edits. Both platforms share 14 group definitions generated from the business portfolio model. Property checks on child records describe the associated property only.
