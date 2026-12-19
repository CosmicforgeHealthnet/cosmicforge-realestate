# Artisan evidence, fieldwork and renewal controls

This guide maps the original Artisan workflows to the v1.1 backend. Test names identify executable checks. The staging CI record tracks runs by revision.

## Registration and field readiness

| Workflow | Authoritative records and checks | Focused tests |
| --- | --- | --- |
| Identity and KYB (VA04) | Provider onboarding presents separate Individual and Business paths. Business registration includes country, registry and number. Classified registration evidence covers registered address, beneficial owners, authorized representatives and signatory authority. Tax registration including applicable TIN evidence, business licences and bank confirmation use restricted evidence references. Payment independently controls beneficiary authentication. | `TestDeclaredBusinessForms`, `TestEntityProofTypes`, `TestBusinessRepresentativeReplacement`, `TestCommonBusinessProofRevocation` |
| Trade and workforce (VA04, VA06, VA39) | Classified Artisan category submissions require qualification and experience. References, portfolio, licences, crew credentials and insurance support the case. Verification owns the decision. Service policy checks certificate and safety evidence. Worker identity and credentials bind to the named worker, membership, category and documents. Active employee cover belongs to that worker. Equipment supply and rental remain Vendor operations, with a separate qualified operator assignment where needed. | `TestCategoryProofTypes`, `TestCompanyFieldTeams`, `TestWorkerProofRevokesOnlyMatchingShift`, `TestProviderCoverage` |
| Coverage, access and emergency response (VA09, VA24, VA26, VA41) | Reviewed profiles carry languages, accessibility and experience. Calendar transfer checks flag insufficient buffers and changes of region. Urgent dispatch windows check region and optional coarse centre and radius. Ranked results expose approximate distance and omit the centre. Assisted access has a named assistant, expiry and restricted scope. | `TestReviewedStorefront`, `TestUrgentRepairs`, `TestProviderPrivacyAndClosure` |
| Professional recommendation (VA43, VA46) | A signed Professional report can inform an Owner maintenance request for the same property. The owner resolves responsibility, requests quotes and approves a quote to assign work. The original finding stays linked. A finding grants no purchase, payment or dispatch authority. | Owner `TestProfessionalAppointmentDueDiligence`, Professional `TestOwnerEngagementProjectionAndProviderUpdates` |
| Safety and complaints (VA38, VA41, VA51) | A customer and assigned worker can independently report abuse on the same booking. Each can read their own filing. Urgent reports route for review. Revoking staff access prevents fresh filings on the assignment. Tenant and guest complaints and reviews rely on the source occupancy and verified visit. | `TestIndependentFieldAbuseReports`, `TestVerifiedFeedbackAndRisk`, `TestResidentVisitComplaints`, Marketplace `TestMarketplaceResidentComplaints` |
| Closure and handover (VA41) | Admin review, legal holds and pending obligations gate closure. A successor's acknowledgement alone cannot close a live booking. Closure revokes access and preserves servicing and retained history. | `TestProviderPrivacyAndClosure`, `TestProviderPrivacyClosureRealProcess` |

## Renewal reminders

Migration 207 adds the `provider_upcoming_renewals` view. The existing `sweepNotices` worker picks at most 50 new reminders per cycle in deadline order. The reminder window is seven days. It does not change any expiry, grace period or approval.

* For active, approved categories the effective deadline reflects the earlier legal or category proof cutoff. The workspace owner receives the reminder.
* Insurance uses the verified coverage deadline, bounded by the policy end. Personal employee policies go to their submitting worker while the named field membership is active. The owner cannot inherit those reminders.
* A unique recipient, workspace, kind, source and deadline combination prevents duplicate queue entries. A renewed proof with a later deadline qualifies afresh when it reaches the window.
* Before each request to Notification, the worker checks the same current scope, account status and privacy restrictions. Closed workspaces, suspended grants, superseded evidence, revoked policies and revoked memberships suppress stale retries. The ACCOUNT template `artisan.provider_renewal` contains no document, policy or customer details. Notification controls delivery preferences and channel receipts.
* Use `GET /notification-status` to inspect delivery outcomes. Existing retry limits and the exhausted-notice recovery path apply. A notice cannot replace a live Verification read. A failed delivery cannot extend authority. If rolling back the worker, retain migration 207 once reminders have been persisted. Its down migration refuses to discard existing receipt history.

See `TestProviderRenewalReminders`, `TestProviderActivityNotices` and Notification `TestProviderActivityTemplates`. Named shift risks continue through the separate workforce alert path covered by `TestTemporaryConstructionWorkforce` and `TestRecurringSecurityTeams`.

## Offline field records

Obtain the booking-specific device grant and request the minimal offline context. Encrypt cached data on the device. Discard it on revocation or expiry. Each operation supplies the device, grant, unique operation ID, observed time and booking version. The server verifies assignment and records receipt time independently.

`CHECKLIST`, `TIME` and `PROGRESS` capture observations. `EVIDENCE` additionally requires the current lead's scanned, restricted visit media for that booking and purpose. These notes cannot clear a stop, sign off the safety checklist, approve attendance, change visit status, grant access or release funds. Online operations retain their separate approval gates.

Retry an uncertain submission with the exact same operation. Altering the payload under the same operation ID conflicts. Stale booking versions enter review while the device and assignment remain authorized. Revoked devices lose access. Arrival and departure observations remain pending until reconciled.

`TestServiceAppointments` exercises checklist, time and evidence capture and replay. `TestCompanyFieldTeams` covers pending attendance, device revocation, conflict review and stop-work. `TestVendorEmergencyAndRecurringRealProcess` exercises the gateway journey.
