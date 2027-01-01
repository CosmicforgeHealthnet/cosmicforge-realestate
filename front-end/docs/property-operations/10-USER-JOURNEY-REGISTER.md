# Journey register

IDs here follow the master assignment.

| IDs | Current evidence |
|---|---|
| J01, J02 | Canonical account entry implemented. Web fixture covers sign-in, invalid code and session readback after reload. Flutter widget fixtures cover code and ordered setup. The signed-gateway web journey passed registration, authenticator enrolment, identity evidence through verified status, personal workspace import and dashboard load. Android registration through those stages passed via the signed gateway. The Android emulator separately passed returning-user authentication and session restoration through the signed gateway. |
| J03–J05 | Company creation, invitation acceptance and switching connected. Three-workspace browser fixture passed. Company creation passed in the signed-gateway browser smoke test. Company isolation passed in a separate signed-gateway Go test. Native acceptance remains open. |
| J06 | The signed-gateway browser test passed personal property draft creation after identity verification. Company property reads are available. Android and web passed the ownership claim through verified status. Corrections and iOS acceptance remain open. |
| J07 | Web and Flutter connect personal listing drafts, transaction terms, base pricing, previews and server transitions. The signed browser test reached the missing photos checklist. Full listing evidence, media, fees, business parity and publication rehearsal remain open. |
| J08–J09 | Personal tenancy and rent obligation readback is connected on web and Flutter. Lifecycle actions and reconciliation acceptance remain open. |
| J12 | Personal and company professional directory and quote requests are wired on web and Flutter. Appointment and engagement lifecycles remain open. |
| J13, J19 | Initial maintenance reporting and short-let reservation readback available on both personal clients. Completion, vendor, checkout and refund journeys remain open. |
| J10–J11, J14–J18, J20–J23 | Full lifecycle journeys remain open. |
| J24 | Personal status-bar selection opens the corresponding server-filtered property list. Browser fixture passed. Other chart drill-downs are open. |
| J25 | Personal web and Flutter portfolio report and PDF queue are connected. Browser fixture verifies status readback and the authorised link. Live storage and client-to-Gateway verification remain open. |
| J26, J27 | Web and Flutter guide through the creation of a real property draft. Broad module coverage remains open. |
| J28 | Browser light/dark setting reload and responsive fixture verified. Android/iOS device persistence awaits testing. |
| J29 | Existing Flutter fixture covers offline read and workspace reselection. Browser and physical-device interruption journeys await verification. |
| J30 | Logout tested with browser fixture. Two real identities in the same live client session and restored browser tabs await verification. |

[API rows and status](12-API-INTEGRATION-MATRIX.csv)

J07 personal rental draft through three ready photos, cover, preview, publish and pause passed in signed Chromium. Device publication, non-rental variants and company workflows remain open.

J07 additional signed browser coverage includes changing and confirming an availability note, estimating the lease total, loading price and publication revisions, pausing and copying. The signed change exercised the default status with dates omitted.

J02 includes sign-in with a confirmed phone number and explicit MFA after ending the email session. Recovery tests distinguish opting in, resuming after one file, resuming a submitted review, stale references, cancellation and forgetting access.

J05 navigation coverage includes pinning in Personal, switching to a representative workspace, pinning Team and access, then confirming that no employee tool is offered to the restricted staff fixture. Flutter tests use stale entries in local preferences. Neither test changes a real membership.

J08 personal enquiry segment. Marketplace creates a signed test enquiry for a published listing. An owner opens the enquiry, acknowledges it, saves a private note, qualifies the requirements and closes with a reason. The owner does not create Marketplace identities. Screening, viewing appointments, rental offers and agreement execution need their own evidence.

J08 scheduling. Choose a published or paused listing and open Viewing slots. Select format, start, end and capacity. Confirm on the returned schedule. Cancelling a slot requires a further explicit decision. Customer attendance and rental applications are separate actions.

### J31 · Account consent

Sign in and open Settings → Manage linked accounts. Read the public ID, check current and ended links or request a new link. Select another product and prove control of a contact when using email or phone. Choose the minimum sharing scopes and explain the purpose. Send explicitly. Only a pending incoming request offers approve, decline or report. A pending outgoing request can be withdrawn. Active account links support reporting or revocation. A suspended link offers restoration only when authorised by the service. Check notices and consent history separately. The registry retains independent authentication and determines actual sharing eligibility.

J08 appointments. Marketplace creates a signed request against an active listing. The owner reviews the requested time, records notes, confirms the host and approves. The visitor retrieves a separately protected code. The owner records arrival, then feedback and completion. A proposed new time requires customer acceptance. Cancellation is a separate decision and a no-show cannot be recorded before the start.

J08 applications and offers. A Marketplace applicant requests a published residential rental. Open Applications, start review, assess evidence and record an explicit decision. For approved or conditional records, choose the lease start and duration, draft the offer, review the server price and send. The applicant independently accepts or declines. Check the latest offer state. An accepted offer still requires the separate agreement and activation process.

J08 continues from Marketplace acceptance to Agreements. Reconcile the accepted offer ID, inspect the draft, choose an active jurisdiction template, attach a scanned agreement, save the version, check history, share for review, choose the signing method, attach signed evidence, wait for the customer to confirm separately and explicitly activate. Read back the tenancy identifier. Direct agreements start from an authorised property. Cancellation never confirms a lease.

### J09 and J10 personal tenancy paths

J09 starts with the effective agreement. Confirm possession after payment gates or cancel an unfunded tenancy. Record issued access items, a final return count, the arrival inspection, evidence and owner acknowledgement. Review each rent period and its payment history. Decisions require a reason and separate confirmation. J10 supports proposals, counteroffers, acceptance, decline, withdrawal, departure scheduling, inspection, key reconciliation and an explicit choice of property availability. The agreement workflow handles addenda. See 19 for which branches ran.

J10 includes legal template discovery, draft creation, explicit issue, proof of service or delivery failure, reissue and incoming tenant notice acknowledgement. The tenant response and payment-service settlement are independent. Owners can surrender disputed deductions. Other splits require an operator.

Purchase → matching personal or company party → evidence → claim → review or correction → outcome and contest. Seller objections begin from Sold properties. Only present transitions allowed by the returned version and next actions.

J09 manual assessment re-reads the obligation, current tenancy, effective agreement and property policy. Owners must review and confirm the obligation. No payment is initiated.

J09 Utilities → shared account → versioned percentage rule → meter reading → bill → allocate → dispute → resolve. Preserve the previous distribution during review. A bill records an obligation without moving funds.

J09 Service charges → new draft with currency, dates and unique categories → edit → confirm approval → record billed item → record signed adjustment referencing the original → confirm closure → read back. Paid and actual entries require media. Closed budgets are read-only.

J13 personal maintenance. A self-sourced case continues from triage through written quote, off-platform assignment, extra work, invoicing, photo evidence, acceptance, attestation and warranty. Rejecting all quotes, disputing work and rework are separate choices. The signed journey also cancels a warranty follow-up.

J13 preventive work covers equipment registration, updates, service dates, linked schedules and task generation by the service. An inspection report is informational and does not establish title or contractual terms.

### J19 · Personal hosted stay

Configure a short-let listing, review publication eligibility, receive a Marketplace booking and open its price snapshot. Approve an eligible guest, check in, propose a later departure, check out, review housekeeping, schedule an additional task, document damage and withdraw a claim. A guest decision and off-platform settlement are separate workflows. The browser test supplies the guest from the signed Marketplace test actor. Owner clients have no access to internal booking creation.

J12 request review on both platforms. Open a personal or company request, ask a clarification, read interests and findings, consent only when waivable, review one issued revision and sign in the declared capacity. Declining a quotation or withdrawing closes the request. The server independently checks authority and terms. Receiving a pending mandate does not indicate the professional has begun work.

J12 mandate review begins with the workspace’s paginated mandates. Select the engagement by title, review scope or fee changes, explicitly choose accept or decline, then confirm. The gateway re-reads current terms before submission. Ending a mandate is separately confirmed and does not settle financial obligations.

J26 and J27 extend to J12 on both clients. Choose a service, check availability, select a property, enter the brief and submit. Only a scoped success receipt completes the request path. Quote and mandate review finish separately from any commercial decision.

J12 follows an active mandate into its data room. The owner asks or answers a question. The warnings register acknowledges an open warning without resolving it. J16 work reviews pin the terms digest and show cost details. Approval and decline are independent of J17 payment authorisation.

J12/J17/J21/J23 · Select an invoice in a mandate, inspect line items, then decide on an individual charge. A company can request an independent decision using the supplied approval terms. A conflict requires another review. The professional dispute and consent actions have no checkout side effect.

J20/J21 · Select a business → My authority → expand direct grants or inspect an approval by status → review the deadline, operation, limit and policy → choose an action, enter a reason and confirm → read the server state. Further levels may still be required.

J12/J23 · Choose the exact delivered revision, review findings and signature status, request clarification and confirm receipt separately. Neither a charge nor a work approval is initiated.

J12/J23/J29 · Review the request and its source mandate, select a file and upload missing parts. Resume from the open screen after interruption. Check scan status and confirm the source and authority before sharing. Obtain a fresh grant with a purpose to open a shared file.

J12 · Start from an ended appointment. A successful handover requires an explicit selection, reason, consent and a validated service receipt.

J23 · Choose the mandate, describe the issue, select eligible shared evidence and request a remedy. From My complaints review the response, accept the proposal, withdraw, escalate after eligibility or appeal dismissal. Each action needs confirmation.

J12/J23 · Accept a time with or without a time-limited site grant. Cancel to revoke the booking grant. Review cancelled events and work handovers in the timeline.

J20/J21 · Create a region, create a branch using its operating time zone and currency, then add a department and team. Reopen each created record and rename it. Lifecycle changes use separate company authority. Moving an existing team or branch between parents remains gated pending the privilege change workflow.

J20/J21 · Start from the employee directory, choose an employee, review their assignment, then choose a permitted action. Handover initiation requires an active different successor and a written reason. Evidence references are optional. Acknowledgement belongs to the designated successor. Completion is distinct from ending membership.

J02 and J30 · End another active session, review sign-in devices, trust or remove a device, review security events, inspect available second factors, review personal verification decisions, remove a push registration. Current sign-in controls stay separate. J03 · Retry interrupted certificate upload or confirmation without selecting the file again, or discard the unconfirmed selection.

J08 and J10 extensions · The customer begins a thread against a viewing. The holder reads, replies, controls contact consent and requests a call. A completed viewing also supports a public response or moderation challenge. An active tenant can separately request permission for specific works. Owners review scope, evidence and expiry before deciding. Revocation affects dependent contracts and payments.

J06/J12/J23 — From Property passports select the registered property, review records, accept or decline a proposed report with an audience no wider than authorised, or withdraw it. Share access for a specific purpose and deadline, then revoke. Request legal review with evidence or respond to an eligible case using the current version. Professionals → Report consent is a separate decision by the report client.

J16 — Select site → New project → name separate contractor and inspector, NGN ceiling, expiry and optional design. Business also requires budget and line. Keep the returned authority reference. Review and approve the current version and digest after any required co-owner consents. Review and approve an inspector’s schedule separately or revoke authority. J17 is a separate payment decision.

J16 handover review requires a current inspected outcome. Accept the exact digest and version to close authority. Business decisions require a separate commercial approval and may attach a versioned certified milestone. The retained acceptance reference and report digest bind defect and aftercare actions. See 19 for the negative gateway case.

J17 and J18 use project-payments.tsx and project_payments.dart. A charge needs a fresh grant, schedule and preview before explicit authorisation. Collection and allocation are separate decisions. The uncertain fixture returns HTTP 503 after checkout and requires a status read. The external fixture covers pending collection. No automatic retry of a charge.

J13–J15 use supply.tsx, supply-data.ts, supply.dart and supply_gateway.dart. Choose a catalogue item or existing artisan service reference → submit proposal → verify current terms → separately authorise → send and reconcile → review supplier status. Review delivery, quotation, dispute, rental confirmation or return, cancellation and claims only in applicable states. No automatic charge or entry.

J11 grant or end permission for the current manager. J13 issue or revoke entry, record a missed appointment, review submitted work and accept or request rework. J23 submit a complaint or eligible appeal. Completing work does not authorise a charge.

J14 begins in the selected property. Save the reference, review the proposal, authorise publication and reconcile. Review each offer against the requested line and committed budget. Proposing the purchase does not approve the order. Re-read the order before a separate decision.

J21 checks current grants and company identity at each action. Authoring a high-risk rule requires MFA at every approval level. A new revision activates immediately and supersedes earlier versions. Activation is an explicit decision followed by a fresh read.

J14/J21 adds independent review requests for publication, pending company orders and quoted artisan work. The server re-reads the supplier record and policy, binds the digest, amount, version, company and requester, and returns a request to track in My authority. No automatic decision or checkout. Web lint and build, ten focused Chromium cases (37.4s), nine Flutter tests and Flutter analysis passed. The new evaluation and submission paths use isolated fixtures. A signed company tender, eligible supplier and independent reviewer remain needed. Inventory checks passed with 4,960 classified, 1,949 required, 542 web mappings, 543 Flutter mappings, 1,406 missing both and 327 with signed gateway evidence including refusals.

J01/J02 follow-up. Check account requirements. Open the personal profile, edit and save, then reload the saved revision. If another device has saved changes, review its newer record before editing again. Add a private contact, re-read it, cancel or confirm removal and verify the resulting list.

J08 personal sale. Open an active property sale, inspect the saved record, enter a blocking title check, resolve with a note, cancel with a reason and confirm the closed record. The signed journey verifies the register and detail again after cancellation.

J08 personal sale data room. An owner opens the room, assigns a file category, selects a recipient and categories, confirms the grant, checks the resulting scope and expiry, revokes access and removes the file. See signed-gateway-registration.mjs and sale_test.dart.

J08 personal seller continuation. Publish a sale listing, receive an offer from a separate signed Marketplace test actor, accept it for external settlement, provide synthetic evidence, wait for the buyer's separate confirmation, finish the required checklist and open a guarded ownership case.

J06 and J08. An eligible owner opens a transfer, succession or incapacity case, or follows a completed whole-property sale. Only the addressed recipient can accept. Evidence follows acceptance, with up to 20 files. Cancellation is available while OPEN or EVIDENCE_PENDING. Review and final authority stay with the backend.

J06 property rights. Inspect a property, invite a representative with one permitted capability and future expiry, review and revoke the invitation, read consent history and request consent for an exact property. Incoming role and vote decisions require the corresponding recipient.

J02 privacy extension. Select a purpose and review the configured notice before confirming. Withdraw separately. Submit access, export, correction, deletion, objection or restriction requests. Review the case, confirm the requester when required and inspect the resulting decision or linked report.

J23 owners raise a concern against their own record, add a note or clean files, respond to a reviewer and follow the outcome or withdraw. Only an authorised operator may resolve or reject. Signed coverage ends at withdrawal.

J11 owner delegation. Select a property, enter an exact manager reference and choose explicit responsibilities within a role. Withdraw the proposal or submit assignment terms. Inspect permission versions, edit limits and term, review activity, suspend, resume or revoke where allowed. A proposed assignment remains inactive until the manager responds.

J11 · Personal owner discovery to cancellation. The signed browser uses a separate verified manager, published package and Lagos price book. Confirmed quote scope and version, owner consent, reference read and release. Separate agreement acceptance and subsequent handover remain open.

J11 continues after appointment. A separately authenticated manager accepts the request and signs. The owner verifies the quoted package, reviews grants, signs and waits for activation. The owner can propose and reject a change, accept a mutually agreed change and revoke assignments on termination.

J11 / J17. Review a submitted manager report, respond, publish feedback and file a complaint on a prior mandate. Review the additional service amount and accept or reject. Verify that approval leaves zero collection attempts. Dispute the individual fee or authorise a separate checkout if payable.

J08 and J23 follow-up on both clients covers pass issue, return and end, document share and withdrawal, financing visibility and answering a remedy. Settlement and any payment require their own authorised workflow.

J05 preflight and switch response must agree on role, workspace kind and membership version. J11 and J26 track a requested appointment and a reviewed report separately. J16 includes an authorised construction file read from a completed project.

J05 and J06 recheck the selected canonical property before reading the matching source records. Utility accounts open account-specific readings or bills. Property events use server cursors. Inventory summary and hierarchy have separate sources. Company inventory remains fixture-only for these screens.

J19 guest requests. The hotel responds from Customer inbox in the authorised workspace. The booking stays unchanged until the underlying reservation action has been recorded. The recipient can check the answer through Marketplace. Tests cover a premature completion, acknowledgement, stale version, all requests and guest withdrawal.

J12 personal advice links an identified practitioner to a property or a sale. The owner can request, appoint, cancel, grant or revoke access, accept or dispute a report, rate and link a finding to an existing maintenance request or due diligence item. A link does not resolve an issue. The collection choice records fee terms. It does not authorise a payment.

J12 company work covers named appointments, independent completion, time-limited room grants, revocation, room locking, evidence findings and linking to a transaction condition. Each decision refreshes the record. Professional acceptance, starting work and report submission remain with the practitioner.

J07 · Company offers use the same business workspace as the rest of the app. Draft a rental, commercial lease, building sale, land sale, land lease or off-plan unit. Check publicly visible content before submitting for independent review. The gateway rechecks the place, media and legal standing. A second eligible person can publish using recent MFA. A reviewed offer can be returned. An offer can be paused, resumed or withdrawn as allowed. Record completion with the signed contract reference. No client command takes payment.

J06 company inventory. Open an authorised branch or parent, add a draft, check code, company and parent, then edit with an audit reason. From a property open its units, facilities, rooms or room types. From a development open its phases. History is separately gated by structure:read. The wider verification and activation journeys remain open.
