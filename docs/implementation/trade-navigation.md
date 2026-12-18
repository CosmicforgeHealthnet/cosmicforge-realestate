# Trade navigation and service forms

An authenticated account can use `GET /artisan/trade-mappings` to resolve the 16 original trade codes. Each row points to an example service type, its subcategory, category key and schema version in the published taxonomy. The identifier is a starting point for the form. It confers no provider role, category approval, qualification, publication or booking authority.

For example, `PLUMBING` links to leak repairs and `CLEANING` to regular house cleaning. Pest control has a separate form. Use `GET /categories/{id}/schema?role=ARTISAN&version=1` with the returned service type and corresponding version to start the draft. The authorized editor can read the stored template and version at `GET /artisan/services/{id}/schema`. The stored attributes and version survive subsequent changes to the current category form.

Publication requires active Artisan authority for this workspace and category, the applicable approved policy, the necessary evidence and a moderation decision over that service version. Fixed-price availability uses appointment slots. A quote-only listing takes a separate job request. Public listings withhold private qualification references.

## Verification

Provider integration tests `TestLegacyTradeNavigationAndAgencyForms` and `TestArtisanDirectoryFindsVerifiedListedArtisans` passed locally with race instrumentation on 18 December 2026. They check all original mappings, restricted roles, form validation and saved schema readback. The gateway scenarios use separate registrations and authorities.

- `TestVendorEmergencyAndRecurringRealProcess` verifies plumber publication, urgent and ordinary requests, schedule changes, live worker eligibility and reassignment.
- `TestVendorCleaningAgencyRealProcess` exercises a registered Business Artisan, a distinct product-only Vendor, fixed and quote-only publication, cleaning appointments and lost-device recovery. Its advisory request uses the local versioned recommendations engine. The check rejects a foreign workspace and verifies that the advice neither discloses private booking instructions nor changes the open job. No external AI service is configured.
