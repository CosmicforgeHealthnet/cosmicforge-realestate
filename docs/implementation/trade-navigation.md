# Trade navigation and service forms

An authenticated account can use `GET /artisan/trade-mappings` to resolve the 16 original trade codes. Each row points to an example service type, its subcategory, category key and schema version in the published taxonomy. The identifier is a starting point for the form. It confers no provider role, category approval, qualification, publication or booking authority.

For example, `PLUMBING` links to leak repairs and `CLEANING` to regular house cleaning. Pest control has a separate form. Use `GET /categories/{id}/schema?role=ARTISAN&version=1` with the returned service type and corresponding version to start the draft. The authorized editor can read the stored template and version at `GET /artisan/services/{id}/schema`. The stored attributes and version survive subsequent changes to the current category form.

Publication requires active Artisan authority for this workspace and category, the applicable approved policy, the necessary evidence and a moderation decision over that service version. Fixed-price availability uses appointment slots. A quote-only listing takes a separate job request. Public listings withhold private qualification references.

## Verification

Provider integration tests `TestLegacyTradeNavigationAndAgencyForms` and `TestArtisanDirectoryFindsVerifiedListedArtisans` passed locally with race instrumentation on 18 December 2026. They check all original mappings, restricted roles, form validation and saved schema readback. The gateway scenarios use separate registrations and authorities.

- `TestVendorEmergencyAndRecurringRealProcess` verifies plumber publication, urgent and ordinary requests, schedule changes, live worker eligibility and reassignment.
- `TestVendorCleaningAgencyRealProcess` exercises a registered Business Artisan, a distinct product-only Vendor, fixed and quote-only publication, cleaning appointments and lost-device recovery. Its advisory request uses the local versioned recommendations engine. The check rejects a foreign workspace and verifies that the advice neither discloses private booking instructions nor changes the open job. No external AI service is configured.

The cleaning agency process passed locally in 207.07 seconds under Go race instrumentation on 18 December 2026. Its isolated working snapshot included the Provider API, worker and migrations through 95 plus 103 and 107, with prebuilt companion processes. Two independent company approvals, the full mapping set, both cleaning publications and three booked visits were confirmed. Reporting one installation lost invalidated both job grants. A fresh OTP sign-in still refused it and a replacement installation worked. The deterministic recommendation contained the open job review signal. The optional ranking adapter introduced later has separate integration coverage.

## Private service requests

The Provider inbox at `GET /artisan/job-requests` requires `workspace_id`. Optional filters include `service_id`, `region`, `property_type`, `urgent`, `min_budget_minor`, `max_budget_minor` and `deadline_before`. All filters apply before the 50-row limit. The budget limits include the endpoints and omit undisclosed budgets. The deadline must be an RFC3339 timestamp.

For a direct Marketplace request the currently authorized company owner can record `interest` or `accept-invitation` with the current version. These actions acknowledge an invitation to assess the work. Neither books a visit, grants entry, reserves a crew nor approves expenditure. The service validates live eligibility, listing revision, state and deadline. Managed and Professional requests retain their own source-specific approval path.

The owner can post to `/artisan/job-requests/{id}/clarify`, and the original Marketplace requester can use `/service-requests/{id}/clarify`. Supply a current version, a scope topic and a brief question. Replies also supply the original `question_id`. Only the other party can reply, once and on the same topic. Supported topics cover scope, equipment, materials, dimensions, timing and warranty. Keep personal contact and entry instructions out of scope questions. The service rejects common direct contact patterns. It cannot detect all private text. Read the bounded, versioned record at the corresponding `/clarifications` route. A clarification leaves every priced revision and its digest untouched. Refresh the request version before any subsequent decision. Migration 114 preserves this history.

Provider request lists, quote command receipts and booking history exclude the buyer's private access instructions. A confirmed booking's current lead uses `GET /artisan/jobs/{id}/access-instructions` during the appointment window. Access requires a valid buyer entry grant or active checked-in work, current authority, eligible staff and a clear safety status. A revoked grant cannot open this view. The complete quote digest continues to bind the buyer's original private snapshot.

The focused `TestServiceAppointments` and `TestMarketplaceJobClarifications` race checks passed on 18 December 2026 after the gateway run. They covered duplicate marker and reply refusal, wrong party and topic, malformed filters, budget bounds, delegated readback, alternate request ID rejection, current version, cancellation, private quote redaction and buyer grant revocation. A later gateway rerun must verify the additional inbox privacy assertion on the final revision.
