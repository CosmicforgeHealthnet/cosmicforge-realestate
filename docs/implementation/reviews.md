# Verified feedback and risk reports

VA38 and J34 are in progress. Apply Provider migration 60 after rentals and manufacturing. Marketplace requires the signed Artisan and Media clients. Configure the existing Admin client for the Provider worker. Retain all tables on binary rollback. Downgrade refuses to discard feedback history.

## Review and investigation flow

Marketplace accepts one review per completed order line, service booking, custom order or equipment rental. Provider resolves the author from signed buyer delegation and the seller from the original transaction. A collected order line also requires recorded Payment success, allocation and accepted shipment. Booking feedback requires completion. Ratings out of five include quality and role-specific dimensions. Marketplace sends a transient address hash to exclude matching owners and staff. Provider stores no address hash. An independence declaration is mandatory.

The private `/reviews` pages expose submissions and permitted responses. Company owners respond on the appropriate Vendor or Artisan route. Public `/catalogue/products/{id}/reviews` and `/catalogue/services/{id}/reviews` expose moderated prose, moderated replies and separate per-dimension averages and counts. Buyer IDs, transaction details, unmoderated prose, evidence and risk reports are excluded.

A customer can report a suspicious transaction via `/risk/report`. Marketplace checks evidence ownership, clean scan, readiness and restricted access. Provider binds source facts such as batch, rental serial, booking version and contract references. Reused evidence, repeated text, matching staff accounts, repeated reports and pending recalls supply explainable warning signs for human review.

Provider queues each case in the same transaction as the submission. The worker reconciles up to twenty per pass with stable references, retries due after one minute and verifies signed Admin outcomes. Admin moderation requires a proposer and separate decider. A confirmed high-risk restriction suspends the associated category. Existing commitments remain on record. Affected customers can read current `/risk/alerts` without receiving allegations or reporter identities. The party affected by a decision may challenge it once via `/reviews/{id}/challenge`. An overturned restriction restores the grant only after all such restrictions are lifted and only when its version is unchanged. Expired eligibility remains expired.

Owner `/quality/metrics` separates workspace roles, commitments, completions, no-shows, rework, cancellations, warranty coverage and claims. Quote metrics include request and response counts, time to first quote and approved changes against the original quoted amount. Collection metrics count accepted shipments and report mean time from order creation to inspection.

## Evidence and limits

- Provider `TestVerifiedFeedbackAndRisk` covers incomplete and unrelated transactions, self-review and staff conflicts, duplicate and invalid reviews, missing payment proof, a fake-evidence report, counterfeit and unsafe reports, simultaneous restrictions, alerts, rejected self-approval, role separation, replies and appeals.
- Marketplace `TestReviewEvidenceAndDelegation` covers identity spoofing, evidence ownership and replay.
- Both tests passed with race instrumentation and signed HTTP doubles. The local `TestVendorRentalAndVerifiedReviewRealProcess` run also exercised a customer complaint, a category restriction, appeal, verified rental and feedback through the gateway in 472.41 seconds. Public reviews show the latest fifty posts and aggregate all approved ratings. Other buyer domains, broader conflict checks, external provenance attestations, ranked recommendations, corrective plans and restitution remain outstanding. Alerts currently use an authenticated feed. No external delivery channel was activated.

## Managed service feedback

An authorized property owner or Business account can use `GET` and `POST /supply/orders/{id}/visit/feedback` on its source service. The route requires the existing inspection permissions and recent authentication. The source binds its own approved order and supplier booking. Provider verifies the source, organization where applicable, actor, request, order digest, live version and current report digest. It does not accept a property or seller supplied by the claimant.

Use `kind: REVIEW` with `version`, `report_digest`, `detail`, `independent: true` and `dimensions` including `quality`. Reviews require accepted work. A `COMPLAINT` uses `reason` and `detail`, and includes the current report digest if one exists. Supporting photographs come from the matching submitted report. To challenge a qualifying decision use `APPEAL` with `parent_id` and an explanation. The source relays through signed Provider calls and keeps status reads scoped to the signed account. The receipt includes pending or effective decision, Admin case reference when available, and timestamps. Another employee with payment access does not inherit that account's complaint. Marketplace identities and direct account IDs cannot substitute for source authorization. A complaint cannot post a refund or move money.

The manager route is `GET` or `POST /mandates/{id}/supply-commands/{command_id}/feedback`. The current actor must own the committed service command, pass step-up and retain the original live mandate and staff assignment. The manager service verifies the supplier dispatch, checks current authority again after the call, and forwards under its own signed identity to `/internal/v1/vendor-artisan/managed-supply/{id}/manager-feedback`. Provider resolves the booking and checks the actor, source approval, assignment and digest through a fresh Owner or Business grant. Missing or expired authority prevents access. The GET receipt supplies the current booking version and report digest for a subsequent submission. Existing tenant and guest rights require their own source-specific authority.

## Managed service complaints

The Provider receipt for a sponsored visit binds the original authority, source order, booking, completed report and authenticated claimant. Owner, Business and Property Manager recheck their own active grant for each read and submission. A manager acts through the original appointment mandate. The joint readback rejects changed source identifiers or a stale report. No public comment or direct payout follows from creating a complaint.

Focused race tests passed for `TestOwnerSupplyVisit`, `TestBusinessSupplyVisit`, `TestManagerServiceFeedback`, `TestManagerManagedSupply` and `TestServiceAppointments`. The source tests use signed service doubles to exercise authorization, crossed receipts and revoked mandates. The Provider test uses an isolated decision fixture. Guest and tenant filing paths use the separate proof described below.

## Tenant and guest feedback

The signed-in Marketplace customer calls `GET /resident-visits/{id}?relationship=TENANT` with an Owner tenancy ID, or `relationship=GUEST` with an Owner short-let booking ID. Use `before` with the returned `next_before` until the cursor disappears, including after an empty page. The Owner service checks that the original customer moved in or checked in. It returns up to 50 approved service commands bound to the exact unit, with matching grant and projection digests. Provider additionally requires an actual service check-in inside this customer's occupancy window. A property-wide service, a pending booking or a contact detail confers no access.

The page shows only the service command, visit version, scheduled start, state and the caller's own case history for this occupancy. Use `POST` on the same path with an idempotency key, `command_id`, current `version`, `reason` and `detail`. Up to eight distinct private evidence files owned by the caller may accompany a complaint. To appeal a cleared report, supply `appeal_of` and grounds in `detail` and omit `reason`. An urgent report enters the existing independent review queue. Other customers, including another occupant at the same address, cannot read or appeal it.

For a completed service with matching submission and acceptance records, the resident may instead send a `public_review` object containing `independent_unpaid: true` and `dimensions` alongside `command_id`, current `version` and `detail`. Rate `quality` from 1 to 5. Optional dimensions include `cost_accuracy`, `punctuality`, `communication`, `cleanliness`, `workmanship`, `safety` and `warranty`. Exclude evidence files, contact details and complaint fields. Marketplace derives the related-party check from its own active account. The same booking permits only one customer review across the purchaser and all eligible residents. A private complaint remains available independently to each resident.

The review enters moderation. The original reviewer can see a separate `reviews` history and appeal a removed review or an approved provider response with `appeal_of` and `detail`. The current occupancy grant must still identify the same visit. No resident receives property, payment or commissioning authority from this workflow.

On 19 December 2026 the Owner, Marketplace and Provider race tests `TestResidentVisitAuthority`, `TestMarketplaceResidentComplaints` and `TestResidentVisitComplaints` passed separately. They exercised a real lease and short-let in Owner, signed service doubles between domains, crossed digests, expired access, source outages, stale visit versions, privacy and appeal ownership. The Marketplace and Provider reruns also verified the public review path, rejection of caller-supplied identity data, independent rating requirements, accepted work, cross-occupant duplicate refusal and a private appeal. Business hotel stays and property-wide work are outside this authority.

## Supervisor triage

Use Admin `GET /vendor-artisan/escalations` for the supervisor's list. The response distinguishes open, acknowledged and resolved escalations and shows only triage metadata. An independent supervisor with a fresh MFA code can `POST /vendor-artisan/escalations/{id}/acknowledge` with the current case `version`. Claiming or changing the case invalidates stale requests. Acknowledgement keeps the current case state, assignee, evidence access and decision authority unchanged.

Use `GET /vendor-artisan/queue-report` with RFC 3339 `from` and `until` for a half-open intake period up to 93 days. This is a current report on cases received in that period. It groups by queue and severity and shows assignments, late decisions, escalations, acknowledged cases, delivered alerts and Provider enforcement receipts where available. Reviewers without supervisor access cannot load this report.

## Specialist queues

Admin reviewers and supervisors use `GET /vendor-artisan/triage?queue=inspections`. A response carries the original case ID, primary queue, severity, due date, assignment and decision metadata. One case can appear under multiple specialties. Use `before` for another 50 rows, and narrow results with `category_key`, `state`, `role`, `reason` or `source_kind`.

- `categories` and `companies` use signed Provider case facts. The legal type on new eligibility and feedback records comes from the original workspace. Older cases without this field stay in their primary queues.
- `products`, `services` and `inspections` identify moderation requests. A true `inspection_supplied` flags a product draft containing an inspection reference. Only authorized case reviewers can see the reference. Opening the document requires separate protected Media access.
- `deliveries`, `returns`, `workmanship`, `emergencies`, `rentals`, `fraud`, `reviews`, `privacy`, `insurance`, `incidents` and `mixed` select specialist work by the original transaction, case family, complaint reason and observed risk signals. A complaint or a risk signal alone cannot assign fault. New feedback includes mixed checkout and urgent booking flags derived at submission. The original signed decisions and separate payment and verification authorities still govern remedies.

## Corrective actions after a confirmed report

A workspace owner can request remediation through `GET` and `POST /reviews/{id}/remediations` with the report ID. The GET response supplies the source case ID, reported listing ID, original version, decision and dated action history. It omits the customer's original testimony. The separate challenge route remains available to dispute the original finding.

1. Pause the affected listing and save a changed draft for that same product or service. The new version must exceed the reported version.
2. Submit the `source_case_id`, `listing_version`, `cause`, `correction` and `prevention` with an idempotency key. Each explanation needs 10 to 1500 characters. One pending or verified plan is allowed per report. A rejected or superseded plan requires another changed revision.
3. Admin receives a `PROVIDER_REMEDIATION` case. Provider calculates both revision digests from its immutable listing records. Admin checks the original finding, report, role, listing and version. Claiming the case and the usual independent proposal and decision controls apply. No payment or account restriction can be issued against a remediation.
4. Provider checks the signed decision against the exact plan and rechecks the draft before accepting `VERIFIED`. A stale correction is `SUPERSEDED`. A pending appeal delays verification. The worker retries unavailable sources and emits `artisan.remediation.changed.v1` on state changes.

Verified corrections leave the original finding and historical quality counts intact. Only the matching complaint ceases to block reinstatement. Other restrictions, superseding grant changes and expired credentials continue to apply. The corrected draft still goes through normal publication review.

The Admin category queue is also available at `GET /vendor-artisan/categories` with the same filters as the `categories` triage view.

## Investigation signals

Investigators can inspect independent source observations alongside the allegation. Signals cover owner token reuse in the preceding 24 hours, a reported device loss on the assignment, work progress without recorded arrival, withdrawn visit evidence, an already recorded refund, incomplete production stages, unverified collection, a stock item mismatch and a related supplier approval. An incomplete legacy arrival record or a legitimate refund can trigger review. These observations cannot decide a case or alter funds.

The order evidence chain follows actual shipment reservations and stock lots. Only a matched procurement receipt can supply an upstream profile or supplier workspace. Production links come from the finished lot receipt. Stock and equipment serial comparisons use a digest. A goods review also requires the Payment intent, allocation, accepted quote reference and terms digest on the same hold. A buyer can still file a private report for an unverified collection.

Intake compares the accepted line with the original variant, amount, unit and quantity. It checks accepted shipment quantities against stock reservations on the same hold, workspace and SKU. For an assessed visit, it checks the approved estimate digest, price, line items and scope against the booking. Separate signals identify missing links and changed values. Missing evidence in a legacy record still requires human interpretation. Marketplace customer pages, public reviews and notification text exclude these private source facts.

## Conflicts before award

With Provider migration 195, submit `resource_kind`, `resource_id`, `version` and `relationship` to `POST /conflicts/declarations`. Use the current version of a submitted `PURCHASE_BID` or pending `SERVICE_REQUEST`. For a supplier's unallocated `PROJECT_OFFER` use its immutable offer ID and version 1. Only a party to the decision can file a declaration. Provider checks the owner's service or purchase authority, the supplier's bid or the active purchasing agent's warehouse scope.

A commissioned contractor or inspector uses `POST /project-supply/{id}/declarations` through Professional Services. A `PROJECT_REQUEST` declaration uses the request ID and version. A `PROJECT_OFFER` declaration uses the candidate ID. Provider rechecks the signed project and schedule line. A disclosure on the request applies to all of its pending awards. A disclosure on a single offer or purchase bid lets unrelated offers proceed.

Choose `NONE`, `FAMILY`, `FINANCIAL`, `OWNERSHIP`, `EMPLOYMENT` or `OTHER`. No family names or contact information are needed. A disclosed relationship blocks the affected pending acceptance with `CONFLICT_OF_INTEREST`. A later independence statement cannot erase the disclosure. Existing awards remain intact. A declaration alone cannot impose a penalty or decide a fraud case. A Provider participant can retrieve their own private receipts at `GET /conflicts/declarations` and pass `next_before` as `before` for another page. Preserve those receipts during rollback.

The local race run through Provider 200 passed `TestConflictProcurement` in 15.31 seconds, `TestConflictProjectAwards` in 14.28 seconds and `TestVerifiedFeedbackAndRisk` in 14.74 seconds. A conflicted offer was blocked while a different supplier could proceed. The inspector's project-wide interest blocked the remaining offer without changing approved spending. `TestServiceAppointments` checked the same refusal for an otherwise valid service quote. Professional `TestIndependentProjectApproval` passed in 3.333 seconds, including a crossed disclosure receipt. These checks use signed partner test services and isolated database fixtures.
