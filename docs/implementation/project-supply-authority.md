# Project supply authority

The Individual Owner and Business Operations services issue the property approval used by Professional Services. A grant commits a spending ceiling in the source service. It does not collect funds or certify a person. Professional Services owns the contractor and inspector credential checks and the bill of quantities (BOQ).

## Approval sequence

Use the authenticated prefix `/api/v1/owner` or `/api/v1/business`. Send an idempotency key and a recently authenticated session on changes.

1. POST `/project-authorizations` with `property_id`, distinct `contractor_account_id` and `inspector_account_id`, scope, currency NGN, `budget_minor` and `expires_at`. Business also needs `budget_id` and `budget_line_no`. The source generates project, contract and grant IDs. Only the draft is returned.
2. Read the proposal at GET `/project-authorizations/{id}`. The primary owner needs current verified ownership, active identity and the property consent threshold. The proposal requests consent from the other account-linked principals. Business checks current operating authority, KYB, compliance, active property cost centre and open fiscal period covering the expiry. The proposer needs company finance write and property projects write permissions.
3. POST `/project-authorizations/{id}/approve` with the pending version and digest. A successful response contains the new approved grant version and digest. Use these for the contractor workflow. A single commitment per grant counts against Business budget availability alongside ordinary expenses.
4. Once the inspector checks the contractor's proposal, GET `/project-authorizations/{id}/schedule`. The source requests the schedule by contract ID from the signed Professional Services API configured with `PROFESSIONAL_SERVICES_SERVICE_URL`. POST to the same path with `version` equal to `boq_version` and the exact schedule digest. Changes to items, grant, version or ceiling invalidate approval. A second schedule cannot overwrite an approved copy.
5. POST `/project-authorizations/{id}/revoke` with grant version, grant digest and reason. Professional Services can no longer read the grant or schedule. Historical commitments remain recorded. Business releases an unused reservation on revocation before schedule approval. Approved schedules keep the reservation for reconciliation, including after expiry. This flow has no automatic release for open obligations.

Business decisions require a reason, company finance approval and property projects write permissions. Grant and BOQ approvals each consume a separate independent `COMMERCIAL_EXPENSE_APPROVAL` in company scope with the approved amount and currency. Provide its ID as `approval_id`. The approval operation must contain exactly `project_authorization_id`, `digest`, `budget_id`, `budget_line_no` and `decision` (approve or schedule). The relevant digest is the pending grant digest or the inspected BOQ digest respectively. A replacement budget is blocked while commitments remain.

## Service reads and verification

Only signed Professional Services calls can read GET `/project-authorizations/{id}` and GET `/project-authorizations/{id}/schedule?digest=…` beneath `/internal/v1/owner` or `/internal/v1/business-supply`. The responses contain the shared ProjectGrant or ProjectSchedule in the data envelope. A stale mandate, revoked authority or absent approval cannot be replaced with caller-supplied data.

The focused PostgreSQL integration tests are `TestOwnerProjectAuthority` and `TestBusinessProjectAuthority`. They use a local HTTP double for the Professional Services schedule, test signed caller restrictions, digest checks and withdrawal, and check Business budget enforcement. These tests cover the source services in isolation.

## Design evidence

A source can attach a prior design using both `design_appointment_id` and `design_report_id` on the initial project proposal. In Owner, select the accepted signed report from a property survey or other non-sale professional engagement. In Business, select a completed ARCHITECT or ENGINEER appointment at the authorized property and a document recorded against that appointment. A mismatched property, report or unfinished source appointment blocks proposal and subsequent grant reads.

The grant binds the appointment ID and a digest over the source, property, appointment and report reference. It does not disclose the raw report identifier downstream. Professional Services checks its own completed appointment or accepted engagement, requires the identical report and revalidates the architect or engineer's active credential before accepting the contract or serving approved project evidence. The designer must be distinct from both contractor and inspector. Wait for the accepted appointment to synchronize if the projection is still pending.

The approved schedule and final handover carry that same design digest. Grant approval covers the exact design. A replacement design needs a new source decision. Existing proposals without a design retain their prior digest representation. This check binds an existing report reference and does not issue planning permission, determine title or release funds.
