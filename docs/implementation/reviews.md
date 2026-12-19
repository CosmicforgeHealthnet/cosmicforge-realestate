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

Focused race tests passed for `TestOwnerSupplyVisit`, `TestBusinessSupplyVisit`, `TestManagerServiceFeedback`, `TestManagerManagedSupply` and `TestServiceAppointments`. The source tests use signed service doubles to exercise authorization, crossed receipts and revoked mandates. The Provider test uses an isolated decision fixture. Guest and tenant filing paths require separate proof.
