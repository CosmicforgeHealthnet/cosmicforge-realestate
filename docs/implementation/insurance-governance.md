# Provider insurance, incidents and case enforcement

VA39 and VA51 support parts of J34. Apply Provider migration 63 after 60 and Admin migration 9. Configure the signed Provider, Admin, Verification and Media clients. Preserve claim history, restriction bindings and pending enforcement on rollback. Both migrations refuse a downgrade that would discard this evidence.

## Verified coverage

A workspace owner submits `POST /insurance/policies` against an active role and category. A qualified Artisan staff member submits their own employee cover against their membership. Business evidence must belong to the workspace. Personal evidence must belong to the applicant. Use a clean, ready `VERIFICATION_DOCUMENT` with `DOMAIN_RESTRICTED` access. Policy numbers and original evidence stay out of public and buyer projections.

Verification accepts Provider `INSURANCE_COVER` requests with a role, workspace, category, legal subject and policy digest. Employee verification additionally requires the named membership. Provider checks the signed reference, type, ID and subject on every relevant readback. The existing Property Manager format stays supported. A renewal creates a new immutable policy version. The worker refreshes up to 20 due checks per pass, leases each for one minute and schedules another check in 15 seconds for submitted or processing evidence. A verified policy is checked again within five minutes or sooner at expiry.

Admin publication rules may require `required_cover`. Shared kinds are public liability, vehicle and equipment. Vendor additionally supports product and goods in transit. Artisan additionally supports workmanship, employee and job cover. Commerce and dispatch recheck current Verification results. Named workers must have employee cover through the appointment end when required. An operator-required rental also requires equipment cover through the rental end.

## Source filing and insurance

Marketplace customers and Provider owners can file `/complaints` and `/incidents` for their booking, rental, custom order or order line. Assigned field staff may also use `/artisan/jobs/{id}/incidents`. The signed caller and authoritative transaction determine the parties. Incidents require the time and private, scanned evidence. The reporter's complaints feed lists applicable coverage from the time of loss and tracks the Admin case. A company owner cannot read an employee's private policy number or personal files from that feed.

Use `POST /insurance/claims` with the incident and eligible policy reference. Only the claimant can retrieve the timeline, add evidence or refer the claim. Referral freezes the evidence and hashes the scope. Without a licensed adapter the state remains `EXTERNAL_ACTIVATION_PENDING`. The `record-outcome` command only requests authoritative readback. An injected insurer can report inspection, repair, replacement, denial or a settlement reference. Worker batches are limited to 20 with a five-minute retry. A mismatched referral digest, policy or claim cannot update the record. A settlement stays `AWAITING_PAYMENT_CONFIRMATION`. No payout, deposit change, warranty replacement or financial release follows from an insurer decision.

## Governance

Reviewer and supervisor queues under `/api/v1/admin/vendor-artisan` cover accounts, roles, listings, recalls, complaints and appeals. Filters include state, role, reason and source kind. The last ID supplies the next `before` cursor. Urgent cases currently use a four-hour triage target and ordinary cases use three days. These are operational defaults. The role case oversight route reads matching company, category, employee and coverage verification references from Provider. Verification owns the decisions.

Existing case claim, notes, proposal, return, MFA decision and appeal routes remain in force. Admin queues each Provider feedback decision transactionally and retries signed delivery to `/internal/v1/vendor-artisan/admin/decisions` in batches of 20 with a one-minute increasing delay capped at an hour. Provider verifies the case, version, exact evidence digest, outcome and two independent reviewers against Admin readback. The same transition handles fallback polling. The queue shows attempts, confirmed receipt and resulting category state. An ordinary complaint cannot suspend an account. Category enforcement leaves existing commitments in place.

Global restriction of an Artisan account requires a decided Business dispute naming that exact `artisan-service:account:<uuid>` counterparty, an authorised restriction and an existing assignment in that organisation. Provider binds the restriction and case to the account, audits status changes and revokes sessions on suspension. Business may acknowledge matching receipts only. Lifting requires the original binding. Legacy cases without a verified target do not authorize new restrictions.

## Evidence and outstanding work

Focused integration tests cover role and employee binding, mandatory coverage through dispatch, expired or revoked evidence, customer and worker relationship checks, private attachments, forged insurer outcomes, pending external activation, signed delivery, retry after a substituted receipt, appeals and restriction scope. Tests use local PostgreSQL and Redis plus signed service doubles. See `TestProviderCoverage`, `TestCustomerIncidentEvidenceAndClaim`, `TestProviderEmployeeCover`, `TestVerifiedFeedbackAndRisk`, `TestProviderGovernanceQueuesAndReceipts` and the existing Admin dispute, Property Manager, crew and rental regressions.

`TestVendorRentalAndVerifiedReviewRealProcess` now includes an unsafe-work incident, employee safety stop, scoped cover, private claimant evidence, a disabled insurer, an independently reviewed fraud complaint, a restriction and an appeal. The extended gateway scenario passed in a local, race-instrumented process run using an isolated working snapshot and cached companion binaries. See [rental evidence](rentals.md) for the scope of that run. A category appeal can clear the customer alert while the linked work stop remains open.

Additional claimant domains, insurer-funded Payment settlement, licensed external activation, independent operational approval of triage targets, automated escalation notices and broader corrective plans remain outstanding. Policy limits are recorded in NGN. No live insurer, money movement or deployment was activated.
