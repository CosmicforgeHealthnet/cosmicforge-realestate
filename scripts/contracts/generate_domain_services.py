#!/usr/bin/env python3
"""Contracts for the domainkit services (marketplace customer side,
artisan, professional-services, admin). property-manager-service generates
its own contracts from its Go route registry (go run ./cmd/apidocgen).

Generates, from one reviewed description per route and per event:
  contracts/public/openapi/<domain>.yaml          gateway actor/public API
  contracts/internal/openapi/<service>-domain.yaml signed internal API
  contracts/events/<dir>/<type>.schema.json       produced event schemas
  postman folders 01, 05, 06, 07

The route lists are verified against the Go registrations (App.Public,
App.Actor, App.Internal closures plus the shared domainkit account routes):
an undocumented or stale route fails --check, as does any drift in output.
"""
import glob
import json
import re
import sys
import tempfile
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
UUID = {"type": "string", "format": "uuid"}
TIME = {"type": "string", "format": "date-time"}
DATE = {"type": "string", "format": "date"}
S, I, B = {"type": "string"}, {"type": "integer"}, {"type": "boolean"}
UUIDS = {"type": "array", "items": UUID, "maxItems": 20}
PRODUCT_DRAFT = {
    "region": S, "delivery_terms": S, "return_terms": S, "warranty_terms": S,
    "workspace_id": UUID, "category_type_id": UUID, "schema_version": I, "media_ids": UUIDS,
    "title": S, "description": S, "currency": {"type": "string", "enum": ["NGN"]},
    "attributes": {"type": "object"}, "listing_modes": {"type": "array", "items": S, "uniqueItems": True},
    "variants": {"type": "array", "minItems": 1, "maxItems": 100, "items": {
        "type": "object", "properties": {"id": UUID, "sku": S, "label": S, "price_minor": I},
        "required": ["sku", "label", "price_minor"], "additionalProperties": False}},
}

ACCOUNT = [
    ("POST", "/auth/register", "public", "Register an account of this domain (no privileged role is self-granted).", {"email": S, "password": S, "display_name": S}, 201),
    ("POST", "/auth/login", "public", "Log in; returns access and refresh tokens.", {"email": S, "password": S}, 200),
    ("POST", "/auth/refresh", "public", "Rotate the refresh token (reuse revokes the session).", {"refresh_token": S}, 200),
    ("GET", "/me", "account", "The authenticated account of this domain.", None, 200),
    ("POST", "/auth/logout", "account", "Revoke the current session.", None, 200),
]

SERVICES = {
    "marketplace": {
        "service": "marketplace-service", "folder": "01 Marketplace", "role": "CUSTOMER", "glob": "services/marketplace-service/internal/customer/*.go",
        "title": "Marketplace customer API",
        "description": "Customer accounts, discovery over Marketplace's listing projection, and checkout journeys orchestrated through the owning services. Marketplace never decides price, stock, reservation, confirmation or money: quotes, holds and reservations are Business decisions, collection is a Business request to the Payment Service, and the customer pays on the Payment intent's hosted checkout (GET /api/v1/payments/payment-intents/{id}).",
        "routes": [
            ("GET", "/listings", "public", "Search published listings (query: q, date_from, date_to). Availability and totals are indicative; the canonical price is the Business quote.", None, 200),
            ("GET", "/listings/{id}", "public", "Listing detail with the projected availability calendar.", None, 200),
            ("POST", "/listings/{id}/views", "public", "Record a listing view (client UUIDv7 view_id) for delivery to Business funnel analytics.", {"view_id": UUID}, 202),
            ("GET", "/managers", "public", "Search verified property managers projected from property-manager-service (query: region_code, service_code, language, max_from_price_minor, limit). Prices are indicative 'from' prices; Marketplace never authors them.", None, 200),
            ("GET", "/saved-items", "actor", "Read private selections. Fetch current product details before checkout.", None, 200),
            ("POST", "/saved-items", "actor", "Add a current variant without reserving inventory.", {"product_id":UUID,"product_version":I,"variant_id":UUID,"quantity":S}, 201),
            ("PATCH", "/saved-items/{id}", "actor", "Change the variant or quantity at a known version.", {"product_id":UUID,"product_version":I,"variant_id":UUID,"quantity":S,"version":I}, 200),
            ("DELETE", "/saved-items/{id}", "actor", "Remove an owned selection.", None, 200),
            ("GET", "/comparisons", "actor", "Read private selections. Fetch current product details before checkout.", None, 200),
            ("POST", "/comparisons", "actor", "Add a current variant without reserving inventory.", {"product_id":UUID,"product_version":I,"variant_id":UUID,"quantity":S}, 201),
            ("PATCH", "/comparisons/{id}", "actor", "Change the variant or quantity at a known version.", {"product_id":UUID,"product_version":I,"variant_id":UUID,"quantity":S,"version":I}, 200),
            ("DELETE", "/comparisons/{id}", "actor", "Remove an owned selection.", None, 200),
            ("GET", "/commerce-carts", "actor", "Read private selections. Fetch current product details before checkout.", None, 200),
            ("POST", "/commerce-carts", "actor", "Add a current variant without reserving inventory.", {"product_id":UUID,"product_version":I,"variant_id":UUID,"quantity":S}, 201),
            ("PATCH", "/commerce-carts/{id}", "actor", "Change the variant or quantity at a known version.", {"product_id":UUID,"product_version":I,"variant_id":UUID,"quantity":S,"version":I}, 200),
            ("DELETE", "/commerce-carts/{id}", "actor", "Remove an owned selection.", None, 200),
            ("POST", "/commerce-checkouts", "actor", "Snapshot selected cart lines for an independent goods checkout.", {"cart_line_ids":UUIDS}, 201),
            ("GET", "/commerce-checkouts/{id}", "actor", "Read a private checkout and any time-limited product subtotal.", None, 200),
            ("POST", "/commerce-checkouts/{id}/quote", "actor", "Check current Vendor stock, product terms and tiers for an NGN product subtotal excluding tax and delivery. No reservation or payment.", {"version":I}, 200),
            ("POST", "/commerce-checkouts/{id}/cancel", "actor", "Cancel an uncommitted goods checkout.", {"version":I}, 200),
            ("GET", "/catalogue/products", "public", "Search approved and effective Vendor listings by title, brand, condition, region, category and availability.", None, 200),
            ("GET", "/catalogue/products/{id}", "public", "Read current public listing terms and indicative variant prices.", None, 200),
            ("GET", "/artisans", "public", "Search verified and listed artisan profiles by trade, region, skill and availability. Returns public profile IDs and no contact or account details.", None, 200),
            ("GET", "/managers/{id}", "public", "One manager, read back live from property-manager-service (source LIVE: current published prices and verified badges); when the service is unreachable the projection is returned as PROJECTION_STALE_POSSIBLE.", None, 200),
            ("POST", "/quotes", "actor", "Ask Business for the canonical quote of a stay; opens a QUOTED checkout.", {"listing_id": UUID, "date_from": DATE, "date_to": DATE, "adults": I, "children": I, "quantity": I}, 201),
            ("GET", "/checkouts", "actor", "The customer's checkouts.", None, 200),
            ("GET", "/checkouts/{id}", "actor", "Checkout reconciled with the Business reservation readback.", None, 200),
            ("POST", "/checkouts/{id}/hold", "actor", "Create the canonical HOLD reservation from the quote through the signed channel-receipt contract, and assert the customer identity to Business.", {"version": I}, 200),
            ("POST", "/checkouts/{id}/pay", "actor", "With explicit consent: provision the customer's own Payment wallet and ask Business to collect the held obligation (Business confirms after its own Payment readback).", {"consent": B}, 202),
            ("POST", "/checkouts/{id}/cancel", "actor", "Cancel a quote locally, or ask Business to cancel the reservation under its source-cancellation policy.", {"version": I}, 200),
            ("POST", "/checkouts/{id}/review", "actor", "Verified-stay review, only after Business reports the stay completed; accepted into Business reputation first.", {"rating": I, "body": S}, 201),
            ("POST", "/listings/{id}/reports", "actor", "Report a live Individual Owner listing (projected from listing.* events); delivered to the owner as marketplace.listing.reported.v1. A repeat of the same report within 24 hours returns the original (duplicate: true).", {"report_type": S}, 201),
        ],
        "internal": [],
        "events": {
            "marketplace.checkout.updated.v1": ("checkout", {"checkout_id": UUID, "listing_id": UUID, "organisation_id": UUID, "property_id": UUID, "state": S, "business_reservation_id": UUID, "business_state": S, "financial_state": S, "version": I}, ["checkout_id", "state"]),
            "marketplace.review.submitted.v1": ("stay_review", {"review_id": UUID, "checkout_id": UUID, "organisation_id": UUID, "property_id": UUID, "rating": I}, ["review_id", "checkout_id", "rating"]),
            # Consumed by individual-owner-service (owner consumer contract, event family 7).
            "marketplace.listing.reported.v1": ("listing_report", {"listing_id": UUID, "report_type": {"type": "string", "enum": ["STALE", "UNAVAILABLE", "DUPLICATE", "MISLEADING", "PRICE_MISMATCH", "FRAUD_SUSPECTED"]}, "report_ref": {"type": "string", "maxLength": 128}}, ["listing_id", "report_type"]),
        },
    },
    "artisan": {
        "service": "artisan-service", "folder": "05 Vendor & Artisan", "legacy_folder": "05 Artisan", "public_alias": "vendor-artisan", "role": "ARTISAN", "glob": "services/artisan-service/internal/usecases/*.go",
        "title": "Vendor & Artisan API",
        "description": "Work and quote requests projected from Business. Acceptance, arrival, completion, staged Media evidence, quotes and warranties are reported to Business before the local commit. Platform-sourced Individual Owner maintenance requests are projected from maintenance.request.* events; quotes and job records go back to the owner as events.",
        "routes": [
            ("POST", "/auth/otp/request", "public", "Request a single-use email sign-in code for a new or returning account. Returns a challenge ID and resend cooldown.", {"email": {"type": "string", "format": "email"}, "purpose": {"type": "string", "enum": ["ACCESS", "REGISTER", "LOGIN"]}}, 202),
            ("POST", "/auth/otp/verify", "public", "Exchange a valid email verification code for access and refresh tokens. New identities receive no Provider roles until approved.", {"challenge_id": UUID, "code": {"type": "string", "pattern": "^[0-9]{6}$"}}, 200),
            ("GET", "/auth/sessions", "account", "List active sessions for the authenticated account.", None, 200),
            ("DELETE", "/auth/sessions/{id}", "account", "Revoke one session owned by the authenticated account.", None, 204),
            ("POST", "/auth/logout-all", "account", "Revoke every session owned by the authenticated account.", None, 204),
            ("POST", "/auth/step-up/request", "account", "Send a short-lived verification code bound to the current session.", None, 202),
            ("POST", "/auth/step-up/verify", "account", "Verify a code for the current session. A step-up code cannot be exchanged for sign-in tokens.", {"challenge_id": UUID, "code": {"type": "string", "pattern": "^[0-9]{6}$"}}, 200),
            ("GET", "/onboarding/options", "account", "List the Vendor and Artisan roles and Individual and Business legal types.", None, 200),
            ("GET", "/categories", "account", "Browse role departments, child categories or name search results from the draft catalogue.", None, 200),
            ("GET", "/categories/{id}/children", "account", "Browse direct children of a catalogue UUIDv5.", None, 200),
            ("GET", "/categories/{id}/schema", "account", "Read the canonical product or service type schema and draft policy.", None, 200),
            ("POST", "/categories/{id}/validate", "account", "Validate draft attributes against a canonical schema. Publication requires independent checks.", {"role": S, "schema_version": I, "attributes": {"type": "object"}}, 200),
            ("GET", "/units", "account", "List catalogue units.", None, 200),
            ("GET", "/vendor/transfers", "account", "Read warehouse transfers and receiving discrepancies for a workspace.", None, 200),
            ("POST", "/vendor/transfers", "account", "Request a warehouse transfer for Vendor stock.", {"lot_id":UUID,"destination_id":UUID,"qty":S,"unit":S}, 201),
            ("POST", "/vendor/transfers/{id}/dispatch", "account", "Debit only available source stock and put it in transit.", {"version":I}, 200),
            ("POST", "/vendor/transfers/{id}/cancel", "account", "Cancel an undispatched warehouse transfer.", {"version":I}, 200),
            ("POST", "/vendor/transfers/{id}/receive", "account", "Confirm the destination and actual receipt. Supply a reason for shortages.", {"version":I,"destination_id":UUID,"qty":S,"reason":S}, 200),
            ("GET", "/vendor/products", "account", "List recent products in an owned workspace.", None, 200),
            ("GET", "/vendor/price-books", "account", "Read the latest price book per SKU, including the product version on which it was set.", None, 200),
            ("POST", "/vendor/products/{id}/prices", "account", "Version a SKU price book. Thresholds are inclusive. Omit the final through_qty for an unbounded tier.", {"sku_id": UUID, "product_version": I, "expected_version": I, "mode": {"type": "string", "enum": ["ALL_UNITS", "MARGINAL"]}, "tiers": {"type": "array", "items": {"type": "object", "properties": {"through_qty": S, "unit_price_minor": I}}}}, 201),
            ("POST", "/vendor/quotes/preview", "account", "Preview a product subtotal for 15 minutes. Excludes delivery, tax and Payment authorization.", {"price_book_id": UUID, "qty": S}, 201),
            ("GET", "/vendor/quotes/{id}", "account", "Read a historical price preview including expiry and tier snapshot.", None, 200),
            ("GET", "/vendor/warehouses", "account", "List warehouses in an owned workspace.", None, 200),
            ("POST", "/vendor/warehouses", "account", "Create a Vendor warehouse.", {"workspace_id": UUID, "name": S, "region": S, "address": S}, 201),
            ("GET", "/vendor/inventory", "account", "List lots with exact quantities, current holds and available stock.", None, 200),
            ("POST", "/vendor/inventory/receive", "account", "Receive a batch in the SKU's unit of sale. Quantity is a decimal string.", {"warehouse_id": UUID, "sku_id": UUID, "qty": S, "unit": S, "batch": S, "owner_ref": {"type": "string", "enum": ["VENDOR", "CUSTOMER"]}, "expires_at": TIME}, 201),
            ("POST", "/vendor/inventory/reserve", "account", "Hold available vendor-owned stock until expiry.", {"lot_id": UUID, "qty": S, "unit": S, "expires_at": TIME}, 201),
            ("POST", "/vendor/reservations/{id}/release", "account", "Release a held stock reservation once.", None, 200),
            ("POST", "/vendor/product-imports", "account", "Preview private drafts with one-based row errors. Valid for one hour.", {"workspace_id": UUID, "rows": {"type": "array", "minItems": 1, "maxItems": 100, "items": {"type": "object", "properties": PRODUCT_DRAFT}}}, 201),
            ("POST", "/vendor/product-imports/{id}/commit", "account", "Recheck and atomically save all rows as private drafts.", None, 200),
            ("POST", "/workspaces/{id}/product-uploads", "account", "Request a restricted product file upload.", {"filename":S,"mime_type":S,"size_bytes":I,"checksum_sha256":S,"purpose":{"type":"string","enum":["IMAGE","CERTIFICATION","SAFETY"]}}, 201),
            ("POST", "/workspaces/{id}/product-uploads/{media_id}/complete", "account", "Complete upload for scanning.", None, 200),
            ("GET", "/workspaces/{id}/product-uploads/{media_id}", "account", "Get workspace product file scan status.", None, 200),
            ("POST", "/vendor/products", "account", "Save a private Vendor product draft and reserve workspace SKUs.", PRODUCT_DRAFT, 201),
            ("POST", "/vendor/products/{id}/submit", "account", "Submit an eligible, complete product version for moderation.", {"version":I}, 200),
            ("POST", "/vendor/products/{id}/publish", "account", "Check the signed moderation outcome, proof and current policy before publication.", {"version":I}, 200),
            ("POST", "/vendor/products/{id}/pause", "account", "Pause publication or review.", {"version":I}, 200),
            ("POST", "/vendor/products/{id}/archive", "account", "Archive an owned product and retain its version history.", {"version":I}, 200),
            ("GET", "/vendor/products/{id}", "account", "Read one owned Vendor product.", None, 200),
            ("PATCH", "/vendor/products/{id}", "account", "Replace the draft content at the expected version, preserving prior versions and SKU identities.", {**PRODUCT_DRAFT, "expected_version": I}, 200),
            ("GET", "/onboarding", "account", "List the signed-in account's onboarding drafts.", None, 200),
            ("POST", "/onboarding", "account", "Create or resume an Individual or Business draft. A verified email is required. A role choice creates a draft application.", {"legal_type": {"type": "string", "enum": ["INDIVIDUAL", "BUSINESS"]}, "roles": {"type": "array", "minItems": 1, "maxItems": 2, "uniqueItems": True, "items": {"type": "string", "enum": ["VENDOR", "ARTISAN"]}}}, 201),
            ("GET", "/onboarding/{id}", "account", "Read one onboarding draft owned by the signed-in account.", None, 200),
            ("POST", "/onboarding/{id}/submit", "account", "Submit completed draft role applications. Previously submitted applications are preserved.", None, 202),
            ("POST", "/roles/applications", "account", "Add a draft for the other role to an owned workspace. Repeated requests preserve existing applications.", {"workspace_id": UUID, "role": S, "categories": {"type": "array", "items": S}}, 201),
            ("POST", "/workspaces", "account", "Create a separate Business workspace with its own legal verification and role application drafts.", {"legal_type": {"type": "string", "enum": ["BUSINESS"]}, "roles": {"type": "array", "minItems": 1, "maxItems": 2, "uniqueItems": True, "items": {"type": "string", "enum": ["VENDOR", "ARTISAN"]}}}, 201),
            ("GET", "/workspaces/{id}/onboarding", "account", "Read onboarding and role application states for the account's workspace.", None, 200),
            ("GET", "/capabilities", "account", "Read workspace role and category states by workspace_id. Commercial actions require fresh checks.", None, 200),
            ("POST", "/roles/{id}/categories", "account", "Request additional canonical categories without changing existing approvals.", {"version": I, "categories": {"type":"array","items":S,"minItems":1,"maxItems":25,"uniqueItems":True}}, 200),
            ("POST", "/roles/{id}/pause", "account", "Pause an active workspace role.", {"version": I}, 200),
            ("POST", "/roles/{id}/renew", "account", "Resume a paused role after checking current evidence.", {"version": I, "category_case_id": UUID}, 200),
            ("POST", "/roles/{id}/withdraw", "account", "Block new work while existing obligations remain serviceable.", {"version": I}, 200),
            ("GET", "/workspaces/{id}/roles", "account", "List requested role categories and their last recorded eligibility reviews. Commercial access requires an effective publication policy.", None, 200),
            ("POST", "/verification-cases/{id}/eligibility-review", "account", "Request or refresh Admin review after legal and category proof verification. The case ID identifies the category evidence.", None, 200),
            ("GET", "/workspaces/{id}", "account", "Read legal details for a workspace owned by the authenticated account.", None, 200),
            ("PATCH", "/workspaces/{id}", "account", "Save versioned legal details before opening a verification case. A registration number is claimed only after Verification confirms the business.", {"expected_version": I, "legal_name": S, "registration_country": S, "registration_registry": S, "registration_number": S}, 200),
            ("POST", "/workspaces/{id}/select", "account", "Select a workspace the signed-in account belongs to. Selection does not grant role permissions.", None, 200),
            ("PUT", "/onboarding/{id}/role-details/{role}", "account", "Save role-specific draft details using the current application version. Categories must belong to the requested role.", {"expected_version": I, "details": {"type": "object", "additionalProperties": False, "properties": {"categories": {"type": "array", "items": S}, "merchant_models": {"type": "array", "items": S}, "regions": {"type": "array", "items": S}, "skills": {"type": "array", "items": S}, "crew_capacity": I}}}, 200),
            ("POST", "/workspaces/{id}/verification-uploads", "account", "Request a signed upload for a private legal document or a document bound to a submitted role and category.", {"filename": S, "mime_type": S, "size_bytes": I, "checksum_sha256": S, "purpose": {"type": "string", "enum": ["CATEGORY_ELIGIBILITY"]}, "role": {"type": "string", "enum": ["VENDOR", "ARTISAN"]}, "category_key": S}, 201),
            ("GET", "/workspaces/{id}/verification-uploads/{media_id}", "account", "Read the scan status for a verification document owned by this legal subject.", None, 200),
            ("POST", "/workspaces/{id}/verification-uploads/{media_id}/complete", "account", "Complete the upload and send the document to Media for scanning.", None, 200),
            ("GET", "/workspaces/{id}/verification-cases", "account", "List legal verification cases, or list category case references for the requested role. Read an individual category case for its current outcome.", None, 200),
            ("POST", "/workspaces/{id}/verification-cases", "account", "Open a legal or category verification draft. Category cases require a submitted application for that exact role and category. Documents must belong to the workspace legal subject.", {"requirement_key": {"type": "string", "enum": ["IDENTITY", "BUSINESS_REGISTRATION", "CATEGORY_ELIGIBILITY"]}, "role": {"type": "string", "enum": ["VENDOR", "ARTISAN"]}, "category_key": S, "media_ids": {"type": "array", "minItems": 1, "maxItems": 10, "uniqueItems": True, "items": UUID}}, 201),
            ("GET", "/verification-cases/{id}", "account", "Read one workspace verification case and its current authoritative outcome.", None, 200),
            ("POST", "/verification-cases/{id}/submit", "account", "Send attached private evidence to Verification for processing. This action does not grant Vendor or Artisan permissions.", None, 202),
            ("POST", "/verification-cases/{id}/refresh", "account", "Read the bound outcome from Verification and record a verified business registration if it is available.", None, 200),
            ("GET", "/profile", "actor", "The artisan's trade profile and credential state.", None, 200),
            ("PUT", "/profile", "actor", "Trade profile: display name, 1-10 trades, ISO 3166 regions, skills, availability (AVAILABLE, LIMITED, UNAVAILABLE), indicative call-out fee and directory listing. Trades are locked while a credential is pending or verified.", {"display_name": S, "trades": {"type": "array", "items": S, "maxItems": 10}, "regions": {"type": "array", "items": S, "maxItems": 30}, "skills": {"type": "array", "items": S, "maxItems": 30}, "availability": S, "callout_fee_minor": I, "fee_currency": S, "listed": B}, 200),
            ("POST", "/profile/verification", "actor", "Open a PROFESSIONAL_CREDENTIAL case (artisan user) with the Media trade credential, submit it and request processing.", {"media_id": UUID}, 202),
            ("POST", "/profile/verification/refresh", "actor", "Read the Verification Service decision back.", None, 200),
            ("GET", "/work-requests", "actor", "The artisan's work requests (query: state).", None, 200),
            ("GET", "/work-requests/{id}", "actor", "One work request.", None, 200),
            ("POST", "/work-requests/{id}/accept", "actor", "Accept an offered assignment.", {"version": I, "reason": S}, 200),
            ("POST", "/work-requests/{id}/decline", "actor", "Decline an offered assignment.", {"version": I, "reason": S}, 200),
            ("POST", "/work-requests/{id}/arrive", "actor", "Record arrival (BEFORE evidence required).", {"version": I, "reason": S}, 200),
            ("POST", "/work-requests/{id}/complete", "actor", "Record completion (AFTER evidence required) with the workmanship warranty.", {"version": I, "warranty_days": I, "reason": S}, 200),
            ("POST", "/work-requests/{id}/evidence", "actor", "Attach Media evidence to a stage (BEFORE, DURING, AFTER).", {"stage": S, "media_reference": UUID, "note": S}, 201),
            ("GET", "/quote-requests", "actor", "The artisan's quote requests.", None, 200),
            ("POST", "/quote-requests/{id}/submit", "actor", "Submit a priced quote with evidence.", {"amount_minor": I, "currency": S, "evidence_refs": UUIDS, "reason": S}, 200),
            ("GET", "/warranties", "actor", "Warranties issued for completed work.", None, 200),
            ("GET", "/owner-work-requests", "actor", "Platform-sourced Individual Owner maintenance requests: open ones (quoting, no provider) for every artisan, assigned ones and warranty claims only for the named provider (query: status).", None, 200),
            ("GET", "/owner-work-requests/{id}", "actor", "One owner work request with the artisan's quote and job records.", None, 200),
            ("GET", "/owner-work-requests/{id}/payment", "actor", "Read payment facts linked to the signed-in artisan's assigned Owner job. Platform settlement and offline acknowledgment are distinct fields.", None, 200),
            ("POST", "/owner-work-requests/{id}/quotes", "actor", "Quote on an open owner request (one per artisan); delivered to the owner as artisan.quote.submitted.v1.", {"provider_display_name": S, "scope": S, "amount_minor": I, "currency": S, "earliest_start_at": TIME, "valid_until": TIME, "warranty_days": I, "evidence_media_ids": UUIDS}, 201),
            ("POST", "/owner-work-requests/{id}/job-events", "actor", "Record a job event on an owner job assigned to this artisan; delivered as artisan.job.event_recorded.v1 with a unique event_id.", {"event_type": S, "note": S, "evidence_media_ids": UUIDS, "amount_minor": I, "occurred_at": TIME, "external_job_ref": S}, 201),
        ],
        "internal": [
            ("GET", "/artisans/search", "Directory search of verified, listed, available artisans (query: trade, region, skill, availability, limit) with completed and rework job counts; no contact details (property-manager-service, individual-owner-service, business-operations-service)."),
            ("POST", "/vendor-artisan/taxonomy/validate", "Admin validates a draft against the imported schema and latest revision."),
            ("POST", "/vendor-artisan/taxonomy/commands", "Admin applies a signed, dual-approved publication rule or retirement."),
            ("GET", "/vendor-artisan/taxonomy/{id}/effective-policy", "Admin or Marketplace reads the effective publication rule including retirement."),
            ("POST", "/vendor-artisan/commerce/quotes", "Marketplace requests a signed product subtotal for the buyer and checkout. No reservation, tax, shipping or payment."),
            ("GET", "/vendor-artisan/products", "Marketplace listing search with effective policy, role and availability checks."),
            ("GET", "/vendor-artisan/products/{id}", "Marketplace readback of an eligible product."),
            ("GET", "/vendor-artisan/artisans", "Public-safe Artisan profile search. Marketplace is the only permitted caller. Returns public profile IDs, no account IDs or contact details."),
            ("GET", "/work-requests/by-assignment/{id}", "Work request projection for a Business assignment (business-operations-service, admin-service)."),
            ("POST", "/accounts/{id}/status", "Suspend or reactivate an artisan account (business-operations-service, admin-service)."),
        ],
        "events": {
            "artisan.onboarding.started.v1": ("onboarding_flow", {"flow_id": UUID, "workspace_id": UUID, "roles": {"type": "array", "minItems": 1, "maxItems": 2, "uniqueItems": True, "items": {"enum": ["VENDOR", "ARTISAN"]}}}, ["flow_id", "workspace_id", "roles"]),
            "artisan.warehouse.transfer_changed.v1": ("warehouse_transfer", {"workspace_id":UUID,"transfer_id":UUID,"version":I,"state":S}, ["workspace_id","transfer_id","version","state"]),
            "artisan.category.eligibility_changed.v1": ("category_case", {"workspace_id": UUID, "role": S, "category_key": S, "state": S, "version": I, "reason": S}, ["workspace_id","role","category_key","state","version","reason"]),
            "artisan.role.state_changed.v1": ("role_grant", {"role_id": UUID, "workspace_id": UUID, "role": S, "state": S, "version": I, "reason": S}, ["role_id","workspace_id","role","state","version","reason"]),
            "artisan.onboarding.submitted.v1": ("onboarding_flow", {"flow_id": UUID, "workspace_id": UUID, "roles": {"type": "array", "minItems": 1, "maxItems": 2, "uniqueItems": True, "items": {"enum": ["VENDOR", "ARTISAN"]}}}, ["flow_id", "workspace_id", "roles"]),
            "artisan.credential.updated.v1": ("account", {"account_id": UUID, "state": S, "verification_id": UUID, "expires_at": TIME}, ["account_id", "state"]),
            "artisan.work_request.updated.v1": ("work_request", {"work_request_id": UUID, "business_assignment_id": UUID, "organisation_id": UUID, "state": S, "action": S, "version": I}, ["work_request_id", "state"]),
            "artisan.quote.updated.v1": ("quote_request", {"quote_request_id": UUID, "business_quote_id": UUID, "organisation_id": UUID, "state": S, "amount_minor": I, "currency": S}, ["quote_request_id", "state"]),
            # Consumed by individual-owner-service (owner consumer contract, event family 5).
            "artisan.quote.submitted.v1": ("owner_work_request", {"request_id": UUID, "provider_ref": UUID, "external_quote_ref": {"type": "string", "minLength": 1, "maxLength": 128}, "provider_display_name": {"type": "string", "minLength": 1, "maxLength": 120}, "scope": {"type": "string", "minLength": 1, "maxLength": 4000}, "amount_minor": {"type": "integer", "minimum": 1}, "currency": {"type": "string", "pattern": "^[A-Z]{3}$"}, "earliest_start_at": TIME, "valid_until": TIME, "warranty_days": {"type": "integer", "minimum": 0, "maximum": 3650}, "evidence_media_ids": {"type": "array", "items": UUID, "maxItems": 10}}, ["request_id", "provider_ref", "external_quote_ref", "provider_display_name", "scope", "amount_minor", "currency"]),
            "artisan.job.event_recorded.v1": ("owner_work_request", {"job_id": UUID, "provider_ref": UUID, "event_id": {"type": "string", "minLength": 1, "maxLength": 128}, "event_type": {"type": "string", "enum": ["ATTENDED", "PROGRESS", "COMPLETION_SUBMITTED", "INVOICE", "PAYMENT_ACKNOWLEDGED", "WITHDRAWN"]}, "note": {"type": "string", "maxLength": 2000}, "evidence_media_ids": UUIDS, "amount_minor": {"type": "integer", "minimum": 1}, "occurred_at": TIME, "external_job_ref": {"type": "string", "maxLength": 128}}, ["job_id", "provider_ref", "event_id", "event_type"]),
        },
    },
    "professional-services": {
        "service": "professional-services-service", "folder": "06 Professional Services", "role": "PROFESSIONAL", "glob": "services/professional-services-service/internal/usecases/*.go",
        "title": "Professional Services API",
        "description": "Professional credentials decided by the Verification Service, appointments and progress certifications projected from Business; findings, reports and certifications require a VERIFIED credential and are reported to Business. Document access is a live, purpose-limited Business decision. Individual Owner appointments are projected from owner.professional_appointment.updated.v1; the professional's updates go back to the owner as professional.engagement.updated.v1.",
        "routes": [
            ("GET", "/profile", "actor", "The professional profile and credential state.", None, 200),
            ("PUT", "/profile", "actor", "Profession and licence number.", {"profession": S, "license_number": S}, 200),
            ("PUT", "/profile/listing", "actor", "Directory listing (display name, ISO 3166 regions, ISO 639-1 languages, indicative fee); separate from the credential. Only verified, listed professionals are found by search.", {"display_name": S, "regions": {"type": "array", "items": S, "maxItems": 30}, "languages": {"type": "array", "items": S, "maxItems": 10}, "fee_from_minor": I, "fee_currency": S, "listed": B}, 200),
            ("POST", "/profile/verification", "actor", "Open a PROFESSIONAL_CREDENTIAL case with the Media licence evidence, submit it and request processing.", {"media_id": UUID}, 202),
            ("POST", "/profile/verification/refresh", "actor", "Read the Verification Service decision back.", None, 200),
            ("GET", "/appointments", "actor", "The professional's appointments.", None, 200),
            ("POST", "/appointments/{id}/accept", "actor", "Accept an appointment.", None, 200),
            ("POST", "/appointments/{id}/start", "actor", "Start an appointment.", None, 200),
            ("POST", "/appointments/{id}/report", "actor", "Submit the report (verified credential required).", {"report_reference": UUID}, 200),
            ("POST", "/appointments/{id}/findings", "actor", "Record a finding with Media evidence (verified credential required).", {"kind": S, "title": S, "evidence_refs": UUIDS}, 201),
            ("GET", "/appointments/{id}/documents/{grant}/authorization", "actor", "Live Business decision on a purpose-limited data-room grant.", None, 200),
            ("GET", "/certifications", "actor", "Progress certification requests.", None, 200),
            ("POST", "/certifications/{id}/review", "actor", "Start the review (verified credential required).", None, 200),
            ("POST", "/certifications/{id}/certify", "actor", "Certify with a certificate reference and evidence (verified credential required).", {"certificate_reference": S, "evidence_refs": UUIDS}, 200),
            ("POST", "/certifications/{id}/reject", "actor", "Reject the certification request.", {"reason": S}, 200),
            ("GET", "/owner-engagements", "actor", "Individual Owner professional appointments naming this professional (owner.professional_appointment.updated.v1).", None, 200),
            ("GET", "/owner-engagements/{id}", "actor", "One owner engagement with the updates sent to the owner.", None, 200),
            ("POST", "/owner-engagements/{id}/updates", "actor", "Quote, decline, start or submit the signed report (verified credential required for REPORT; the licence reference is the Verification credential); delivered as professional.engagement.updated.v1.", {"type": S, "quote_amount_minor": I, "quote_valid_until": TIME, "conflict_declared": B, "conflict_note": S, "report_media_id": UUID, "report_signed": B, "findings": {"type": "array", "maxItems": 100, "items": {"type": "object"}}}, 201),
        ],
        "internal": [
            ("GET", "/professionals/search", "Directory search of verified, listed professionals (query: profession, region, language, limit); no contact details (property-manager-service, individual-owner-service, business-operations-service)."),
            ("GET", "/professionals/{id}/credential", "Credential readback (business-operations-service, admin-service, property-manager-service, individual-owner-service)."),
            ("POST", "/accounts/{id}/status", "Suspend or reactivate a professional account (business-operations-service, admin-service)."),
        ],
        "events": {
            "professional.credential.updated.v1": ("account", {"account_id": UUID, "state": S, "verification_id": UUID, "expires_at": TIME}, ["account_id", "state"]),
            "professional.appointment.updated.v1": ("appointment", {"appointment_id": UUID, "business_appointment_id": UUID, "organisation_id": UUID, "state": S, "action": S}, ["appointment_id", "state"]),
            "professional.certification.updated.v1": ("certification_request", {"certification_request_id": UUID, "business_certification_id": UUID, "organisation_id": UUID, "state": S, "action": S}, ["certification_request_id", "state"]),
            # Consumed by individual-owner-service (owner consumer contract, event family 6).
            "professional.engagement.updated.v1": ("owner_engagement", {"appointment_id": UUID, "professional_ref": UUID, "type": {"type": "string", "enum": ["QUOTE", "DECLINE", "START", "REPORT"]}, "external_ref": {"type": "string", "maxLength": 128}, "quote_amount_minor": {"type": "integer", "minimum": 1}, "quote_valid_until": TIME, "licence_ref": {"type": "string", "maxLength": 128}, "conflict_declared": B, "conflict_note": {"type": "string", "maxLength": 1000}, "report_media_id": UUID, "report_signed": B, "findings": {"type": "array", "maxItems": 100, "items": {"type": "object", "properties": {"ref": {"type": "string", "minLength": 1, "maxLength": 128}, "category": {"type": "string", "pattern": "^[A-Z][A-Z0-9_]{1,39}$"}, "severity": {"type": "string", "enum": ["INFO", "LOW", "MEDIUM", "HIGH", "BLOCKING"]}, "summary": {"type": "string", "minLength": 1, "maxLength": 2000}, "media_id": UUID}, "required": ["ref", "category", "severity", "summary"]}}}, ["appointment_id", "professional_ref", "type"]),
        },
    },
    "admin": {
        "service": "admin-service", "folder": "07 Admin", "role": "REVIEWER|SUPERVISOR (financial policies: FINANCE_POLICY_AUTHOR|FINANCE_POLICY_APPROVER)", "glob": "services/admin-service/internal/usecases/*.go",
        "title": "Admin governance API",
        "description": "Review cases (Business disputes, moderation, financial remedy approvals, high-risk reviews, appeals) under reviewer/supervisor maker-checker. Supervisor decisions require a fresh TOTP code in X-MFA-Code. Dispute decisions are recorded on the Business dispute first; restrictions suspend the account in the owning service; remedy approvals authorise only (execution belongs to the Payment Service). Financial-policy authoring for the Payment Service: FINANCE_POLICY_AUTHOR drafts, edits (version-checked), previews and submits immutable versions; a different FINANCE_POLICY_APPROVER approves the exact version with a fresh X-MFA-Code; activation calls Payment PutPolicy with approval_ref = the Admin approval id and marks ACTIVE only after Payment readback (unknown outcome = ACTIVATION_PENDING_READBACK, reconciled by the worker); supersession and revocation are recorded by Payment and confirmed by readback. The Payment Service remains the sole authority applying financial policy.",
        "routes": [
            ("POST", "/mfa/enrol", "account", "Enrol a TOTP factor (seed sealed at rest).", None, 201),
            ("POST", "/mfa/confirm", "account", "Confirm the TOTP factor.", {"code": S}, 200),
            ("GET", "/cases", "actor", "Review queue (query: state, kind).", None, 200),
            ("GET", "/cases/{id}", "actor", "Case with its append-only notes.", None, 200),
            ("POST", "/cases/{id}/notes", "actor", "Append a note with evidence references.", {"note": S, "evidence_refs": UUIDS}, 201),
            ("GET", "/restrictions", "actor", "Account restrictions (query: state).", None, 200),
            ("POST", "/cases/{id}/claim", "actor", "Reviewer claims an open case.", {"version": I}, 200),
            ("POST", "/cases/{id}/propose", "actor", "Assigned reviewer proposes an outcome.", {"version": I, "outcome": S, "rationale": S}, 200),
            ("POST", "/restrictions", "actor", "Reviewer proposes a restriction grounded in a decided case.", {"case_id": UUID, "subject_service": S, "subject_account_id": UUID, "reason": S}, 201),
            ("POST", "/cases/{id}/return", "actor", "Supervisor returns a proposal for rework.", {"reason": S}, 200),
            ("POST", "/vendor-artisan/categories/drafts", "actor", "Reviewer creates an immutable policy draft.", {"category_type_id": UUID, "role": S, "schema_version": I, "version": I, "effective_at": TIME, "retired": B, "listing_modes": {"type":"array","items":S}, "conditions": {"type":"array","items":S}, "required_proofs": {"type":"array","items":S}}, 201),
            ("GET", "/vendor-artisan/categories/{id}", "actor", "Read the category policy draft and decision.", None, 200),
            ("POST", "/vendor-artisan/categories/{id}/submit", "actor", "Author submits the exact policy digest.", {"digest": S}, 200),
            ("POST", "/vendor-artisan/categories/{id}/approve", "actor", "Separate supervisor approves the digest (X-MFA-Code).", {"digest": S, "rationale": S}, 200),
            ("POST", "/vendor-artisan/categories/{id}/reject", "actor", "Separate supervisor rejects the digest (X-MFA-Code).", {"digest": S, "rationale": S}, 200),
            ("POST", "/vendor-artisan/categories/{id}/publish", "actor", "Supervisor publishes an approved rule and verifies Provider acknowledgement.", None, 200),
            ("POST", "/cases/{id}/decide", "actor", "Distinct supervisor decides (X-MFA-Code).", {"version": I, "rationale": S}, 200),
            ("POST", "/restrictions/{id}/approve", "actor", "Distinct supervisor approves; the owning service suspends the account (X-MFA-Code).", {"reason": S}, 200),
            ("POST", "/restrictions/{id}/reject", "actor", "Supervisor rejects a proposed restriction.", {"reason": S}, 200),
            ("POST", "/restrictions/{id}/lift", "actor", "Supervisor lifts a restriction; the owning service reactivates the account (X-MFA-Code).", {"reason": S}, 200),
            ("POST", "/accounts/{id}/roles", "actor", "Supervisor grants REVIEWER/SUPERVISOR/FINANCE_POLICY_AUTHOR/FINANCE_POLICY_APPROVER to another account (X-MFA-Code).", {"roles": {"type": "array", "items": S}, "reason": S}, 200),
            ("GET", "/financial-policy-families", "actor", "Payment Service policy-family readback (scope validation source).", None, 200),
            ("GET", "/financial-policies", "actor", "Authored financial-policy versions (query: state, policy_key, jurisdiction).", None, 200),
            ("GET", "/financial-policies/effective", "actor", "Payment readback of the policy effective now for a scope (query: policy_key, jurisdiction, currency, contract_type, product) with its Admin version.", None, 200),
            ("GET", "/financial-policies/{id}", "actor", "Version with its maker-checker decisions and the Payment readback of the recorded policy.", None, 200),
            ("GET", "/financial-policies/{id}/preview", "actor", "Read-only validation (against Payment families) and field diff versus the Payment-effective policy; returns the content digest to approve.", None, 200),
            ("GET", "/financial-policies/{id}/history", "actor", "Immutable, trigger-captured history of every version change.", None, 200),
            ("POST", "/financial-policies/{id}/activate", "actor", "Activate an APPROVED version exactly once: Payment PutPolicy (approval_ref = Admin approval id, supersedes the live version of the scope) then readback; 200 ACTIVE/ACTIVATION_FAILED, 202 ACTIVATION_PENDING_READBACK.", {}, 200),
            ("POST", "/financial-policies", "actor", "Author creates a draft version (validated against Payment families).", {"policy_key": S, "jurisdiction": S, "currency": S, "contract_type": S, "product": S, "version": S, "effective_from": TIME, "effective_until": TIME, "cancellation_policy_ref": S, "refund_policy_ref": S, "dispute_policy_ref": S, "adjustment_policy_ref": S, "release_conditions": {"type": "array", "items": S}, "evidence_services": {"type": "array", "items": S}, "schedules": {"type": "array", "items": S}, "requires_custody": B, "human_review": B, "partner_approval_ref": S, "owner_commission_bps": I, "commission_contract_ref": S, "withdrawal_limit_minor": I, "dual_approval_above_minor": I, "allow_self_certification": B}, 201),
            ("PUT", "/financial-policies/{id}", "actor", "Author edits a draft (expected_version required; submitted content is immutable).", {"policy_key": S, "jurisdiction": S, "currency": S, "contract_type": S, "product": S, "version": S, "effective_from": TIME, "effective_until": TIME, "cancellation_policy_ref": S, "refund_policy_ref": S, "dispute_policy_ref": S, "adjustment_policy_ref": S, "release_conditions": {"type": "array", "items": S}, "evidence_services": {"type": "array", "items": S}, "schedules": {"type": "array", "items": S}, "requires_custody": B, "human_review": B, "partner_approval_ref": S, "owner_commission_bps": I, "commission_contract_ref": S, "withdrawal_limit_minor": I, "dual_approval_above_minor": I, "allow_self_certification": B, "expected_version": I}, 200),
            ("POST", "/financial-policies/{id}/submit", "actor", "Author submits the exact draft version for approval (content frozen).", {"version": I}, 200),
            ("POST", "/financial-policies/{id}/revocation", "actor", "Author requests revocation of an ACTIVE version (Payment deactivation after approval).", {"version": I, "reason": S, "effective_at": TIME}, 200),
            ("POST", "/financial-policies/{id}/approve", "actor", "Distinct approver approves the exact version and content digest (X-MFA-Code).", {"version": I, "content_digest": S, "rationale": S}, 200),
            ("POST", "/financial-policies/{id}/reject", "actor", "Distinct approver rejects a pending version.", {"version": I, "content_digest": S, "rationale": S}, 200),
            ("POST", "/financial-policies/{id}/revocation/approve", "actor", "Distinct approver approves the revocation (X-MFA-Code); Payment records the deactivation and Admin marks REVOKED on readback (202 while pending).", {"version": I, "rationale": S}, 200),
            ("POST", "/financial-policies/{id}/revocation/reject", "actor", "Distinct approver rejects the revocation; the version stays ACTIVE.", {"version": I, "rationale": S}, 200),
        ],
        "internal": [
            ("POST", "/cases", "Open a review case by source reference. Only the Provider service may submit PROVIDER_ELIGIBILITY for a workspace, role, category and verification references."),
            ("GET", "/cases/by-source", "Authoritative case readback for the raising service (query: kind, reference)."),
            ("POST", "/cases/{id}/appeals", "Open the single appeal of a decided case."),
        ],
        "events": {
            "admin.case.updated.v1": ("review_case", {"case_id": UUID, "kind": S, "state": S, "operation": S, "version": I, "source_service": S, "source_reference": S}, ["case_id", "kind", "state"]),
            "admin.case.decided.v1": ("review_case", {"case_id": UUID, "kind": S, "outcome": S, "source_service": S, "source_reference": S, "organisation_id": UUID, "parent_case_id": UUID, "amount_minor": I, "currency": S, "execution": {"const": "PENDING_PAYMENT_SERVICE"}}, ["case_id", "kind", "outcome"]),
            "admin.restriction.updated.v1": ("restriction", {"restriction_id": UUID, "case_id": UUID, "subject_service": S, "subject_account_id": UUID, "state": S, "version": I}, ["restriction_id", "state"]),
            "admin.financial_policy.updated.v1": ("financial_policy", {"policy_version_id": UUID, "payment_policy_id": UUID, "policy_key": S, "jurisdiction": S, "currency": S, "contract_type": S, "product": S, "version_label": S, "state": S, "operation": S, "version": I, "content_digest": S, "approval_id": {"type": ["string", "null"], "format": "uuid"}, "supersedes_id": {"type": ["string", "null"], "format": "uuid"}, "superseded_by": {"type": ["string", "null"], "format": "uuid"}}, ["policy_version_id", "payment_policy_id", "policy_key", "state", "operation", "version"]),
        },
    },
}
EVENT_DIRS = {"marketplace": "marketplace", "artisan": "artisans", "professional-services": "professionals", "admin": "admin"}
AREAS = {"marketplace": "marketplace", "artisan": "artisan", "professional-services": "professional", "admin": "admin"}
# Service-specific subject families beyond <area>.> (shared/go/domainkit ExtraSubjects).
EXTRA_FAMILIES = {}


def emitted_pattern(domain):
    alts = [re.escape(AREAS[domain]) + r"\.[a-z_]+\.[a-z_]+\.v1"] + [re.escape(f) + r"\.[a-z_]+\.v1" for f in EXTRA_FAMILIES.get(domain, [])]
    return r'"(' + "|".join(alts) + r')"'


def scanned(cfg):
    src = "".join(Path(f).read_text() for f in sorted(glob.glob(str(ROOT / cfg["glob"]))) if not f.endswith("_test.go"))
    out = {}
    for kind in ("Public", "Actor", "Internal"):
        m = re.search(kind + r": func\(r chi\.Router\) \{(.*?)\n\t\t\},", src, re.S)
        if m:
            out[kind] = sorted((meth.upper(), path) for meth, path in re.findall(r'r\.(Get|Post|Put|Patch|Delete)\("([^"]+)"', m.group(1)))
    return out


def schema(fields):
    return {"type": "object", "additionalProperties": False, "properties": fields}


def envelope():
    return {"type": "object", "properties": {"data": {"type": "object"}}, "required": ["data"]}


def openapi(domain, cfg):
    paths = {}
    for method, path, auth, summary, body, status in ACCOUNT + cfg["routes"]:
        op = {"summary": summary, "operationId": (domain + method + path).replace("/", "_").replace("{", "").replace("}", "").replace("-", "_"),
              "responses": {str(status): {"description": "Success", "content": {"application/json": {"schema": envelope()}}},
                            "default": {"description": "Platform error envelope", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}}}}
        if auth != "public":
            op["security"] = [{"bearerAuth": []}]
            if auth == "actor":
                op["description"] = "Requires an ACTIVE account with role " + cfg["role"] + "."
        else:
            op["security"] = []
        if domain == "artisan" and method == "POST" and path == "/onboarding":
            op["responses"]["200"] = {**op["responses"]["201"], "description": "Existing onboarding draft resumed"}
        if domain == "artisan" and method == "POST" and path == "/roles/applications":
            op["responses"]["200"] = {**op["responses"]["201"], "description": "Existing role application retained"}
        if domain == "artisan" and status == 204:
            op["responses"]["204"].pop("content", None)
        params = [{"name": p, "in": "path", "required": True, "schema": {"type": "string", "enum": ["VENDOR", "ARTISAN"]} if p == "role" else UUID} for p in re.findall(r"\{(\w+)\}", path)]
        if domain == "artisan" and method == "GET" and path == "/workspaces/{id}/verification-cases":
            params.append({"name": "role", "in": "query", "schema": {"type": "string", "enum": ["VENDOR", "ARTISAN"]}})
        if domain == "artisan" and method == "GET" and path in ("/vendor/products", "/vendor/inventory", "/vendor/warehouses", "/vendor/transfers", "/capabilities"):
            params.append({"name": "workspace_id", "in": "query", "required": True, "schema": UUID})
        if domain == "artisan" and path == "/vendor/price-books":
            params.append({"name": "product_id", "in": "query", "required": True, "schema": UUID})
        if domain == "artisan" and method == "GET" and path.startswith("/categories"):
            params.append({"name": "role", "in": "query", "schema": {"type": "string", "enum": ["VENDOR", "ARTISAN"]}})
            if path == "/categories":
                params.extend([{"name": "parent_id", "in": "query", "schema": UUID}, {"name": "q", "in": "query", "schema": S}, {"name": "category_key", "in": "query", "schema": S}])
            if path.endswith("/schema"):
                params.append({"name": "version", "in": "query", "schema": I})
        if method != "GET":
            keys_optional = ("/auth/login", "/auth/refresh", "/auth/logout-all", "/auth/otp/request", "/auth/otp/verify", "/auth/step-up/request", "/auth/step-up/verify", "/listings/{id}/views", "/mfa/enrol", "/mfa/confirm", "/workspaces/{id}/verification-uploads/{media_id}/complete")
            params.append({"name": "Idempotency-Key", "in": "header", "required": method in ("POST", "PUT", "PATCH") and path not in keys_optional, "schema": S})
        if path in ("/catalogue/products", "/vendor-artisan/products"):
            for name in ("q","region","brand","condition","category_key","category_type_id","in_stock","cursor","limit"):
                filter_schema = {"limit": {"type":"integer","minimum":1,"maximum":50}, "cursor":UUID, "in_stock":B, "category_type_id":UUID}.get(name,S)
                params.append({"name": name, "in": "query", "required": False, "schema": filter_schema})
        if "X-MFA-Code" in summary:
            params.append({"name": "X-MFA-Code", "in": "header", "required": True, "schema": S})
        if params:
            op["parameters"] = params
        if body:
            op["requestBody"] = {"required": True, "content": {"application/json": {"schema": schema(body)}}}
        paths.setdefault("/api/v1/" + domain + path, {})[method.lower()] = op
        if alias := cfg.get("public_alias"):
            alias_op = {**op, "operationId": alias.replace("-", "_") + op["operationId"][len(domain):]}
            paths.setdefault("/api/v1/" + alias + path, {})[method.lower()] = alias_op
    return {"openapi": "3.1.0", "info": {"title": cfg["title"], "version": "1.0.0", "description": cfg["description"]},
            "servers": [{"url": "{gateway}", "variables": {"gateway": {"default": "http://localhost:8080"}}}], "paths": dict(sorted(paths.items())),
            "components": {"securitySchemes": {"bearerAuth": {"type": "http", "scheme": "bearer", "bearerFormat": "JWT"}},
                           "schemas": {"Error": {"type": "object", "properties": {"error": {"type": "object", "properties": {"code": S, "message": S, "request_id": S}, "required": ["code", "message"]}}, "required": ["error"]}}}}


def internal_openapi(domain, cfg):
    paths = {}
    for method, path, summary in cfg["internal"]:
        op = {"summary": summary, "operationId": ("internal" + domain + method + path).replace("/", "_").replace("{", "").replace("}", "").replace("-", "_"),
              "security": [{"serviceToken": []}], "responses": {"200": {"description": "Success", "content": {"application/json": {"schema": envelope()}}}}}
        params = [{"name": p, "in": "path", "required": True, "schema": UUID} for p in re.findall(r"\{(\w+)\}", path)]
        if method == "POST":
            params.append({"name": "Idempotency-Key", "in": "header", "required": True, "schema": S})
            op["requestBody"] = {"required": True, "content": {"application/json": {"schema": {"type": "object"}}}}
        if params:
            op["parameters"] = params
        paths.setdefault("/internal/v1" + path, {})[method.lower()] = op
    return {"openapi": "3.1.0", "info": {"title": cfg["service"] + " internal API", "version": "1.0.0", "description": "Signed service-to-service routes (EdDSA service JWT in Authorization, explicit caller allow-list). Never routed by the public gateway."},
            "paths": dict(sorted(paths.items())), "components": {"securitySchemes": {"serviceToken": {"type": "http", "scheme": "bearer", "bearerFormat": "service JWT"}}}}


def event_schema(domain, cfg, etype, spec):
    aggregate, props, required = spec
    return {"$schema": "https://json-schema.org/draft/2020-12/schema", "$id": "https://contracts.cosmicforge.realestate/events/" + EVENT_DIRS[domain] + "/" + etype + ".schema.json",
            "title": etype, "description": "Producer: " + cfg["service"] + ". Subject: realestate." + etype + ". Aggregate: " + aggregate + ".",
            "allOf": [{"$ref": "../../schemas/event-envelope.schema.json"}],
            "properties": {"event_type": {"const": etype}, "producer": {"const": cfg["service"]}, "aggregate_type": {"const": aggregate},
                           "payload": {"type": "object", "properties": props, "required": required}}}


def postman(domain, cfg, prefix=None):
    prefix = prefix or domain
    items = []
    for method, path, auth, summary, body, _ in ACCOUNT + cfg["routes"]:
        headers = [{"key": "Content-Type", "value": "application/json"}]
        if auth != "public":
            headers.append({"key": "Authorization", "value": "Bearer {{" + domain.replace("-", "_") + "_access_token}}"})
        if method != "GET":
            headers.append({"key": "Idempotency-Key", "value": "{{$guid}}"})
        if "X-MFA-Code" in summary:
            headers.append({"key": "X-MFA-Code", "value": "{{admin_totp_code}}"})
        req = {"method": method, "header": headers, "url": {"raw": "{{gateway_url}}/api/v1/" + prefix + re.sub(r"\{(\w+)\}", r"{{\1}}", path), "host": ["{{gateway_url}}"],
                                                               "path": ["api", "v1", prefix] + [p for p in re.sub(r"\{(\w+)\}", r"{{\1}}", path).split("/") if p]}, "description": summary}
        if body:
            example = {k: ("{{" + k + "}}" if v.get("format") == "uuid" else 1 if v.get("type") == "integer" else True if v.get("type") == "boolean" else [] if v.get("type") == "array" else "") for k, v in body.items()}
            req["body"] = {"mode": "raw", "raw": json.dumps(example, indent=2), "options": {"raw": {"language": "json"}}}
        items.append({"name": method + " " + path, "request": req})
    return items


def main():
    check = "--check" in sys.argv
    outputs, problems = {}, []
    collection_path = ROOT / "postman/CosmicForge_RealEstate.postman_collection.json"
    collection = json.loads(collection_path.read_text(encoding="utf-8-sig"))
    total = 0
    for domain, cfg in SERVICES.items():
        found = scanned(cfg)
        documented_actor = sorted((m, p) for m, p, a, *_ in cfg["routes"] if a != "public")
        documented_public = sorted((m, p) for m, p, a, *_ in cfg["routes"] if a == "public")
        documented_internal = sorted((m, p) for m, p, _ in cfg["internal"])
        actor = sorted(found.get("Actor", []))
        if domain == "admin":
            documented_actor = sorted(documented_actor)
        for label, got, want in (("public", found.get("Public", []), documented_public), ("actor", actor, documented_actor), ("internal", found.get("Internal", []), documented_internal)):
            if got != want:
                problems.append(f"{domain} {label} routes: registered {got} documented {want}")
        events = set(re.findall(emitted_pattern(domain), "".join(Path(f).read_text() for f in glob.glob(str(ROOT / cfg["glob"])) if not f.endswith("_test.go"))))
        if events != set(cfg["events"]):
            problems.append(f"{domain} events: emitted {sorted(events)} documented {sorted(cfg['events'])}")
        cfg["events"][AREAS[domain] + ".account.registered.v1"] = ("account", {"account_id": UUID, "roles": {"type": "array", "items": S}}, ["account_id", "roles"])
        outputs[ROOT / "contracts/public/openapi" / (domain + ".yaml")] = json.dumps(openapi(domain, cfg), indent=2) + "\n"
        if cfg["internal"]:
            outputs[ROOT / "contracts/internal/openapi" / (cfg["service"] + "-domain.yaml")] = json.dumps(internal_openapi(domain, cfg), indent=2) + "\n"
        for etype, spec in sorted(cfg["events"].items()):
            outputs[ROOT / "contracts/events" / EVENT_DIRS[domain] / (etype + ".schema.json")] = json.dumps(event_schema(domain, cfg, etype, spec), indent=2) + "\n"
        folder_names = (cfg["folder"], cfg.get("legacy_folder", cfg["folder"]))
        folder = next(x for x in collection["item"] if x["name"] in folder_names)
        folder["name"] = cfg["folder"]
        folder["item"] = postman(domain, cfg, cfg.get("public_alias"))
        if cfg.get("public_alias"):
            folder["item"].append({"name": "Legacy Artisan routes", "item": postman(domain, cfg)})
        total += len(ACCOUNT) + len(cfg["routes"]) + len(cfg["internal"])
    existing = {v["key"] for v in collection.setdefault("variable", [])}
    for key in ["gateway_url", "marketplace_access_token", "property_manager_access_token", "artisan_access_token", "professional_services_access_token", "admin_access_token", "admin_totp_code"]:
        if key not in existing:
            collection["variable"].append({"key": key, "value": "http://localhost:8080" if key == "gateway_url" else "", "type": "string"})
    outputs[collection_path] = json.dumps(collection, indent=2, ensure_ascii=False) + "\n"
    if problems:
        raise SystemExit("Route/event drift:\n" + "\n".join(problems))
    changed = []
    for path, text in outputs.items():
        if not path.exists() or path.read_text(encoding="utf-8-sig") != text:
            changed.append(str(path.relative_to(ROOT)))
            if not check:
                path.parent.mkdir(parents=True, exist_ok=True)
                # Replace only after the whole contract is written, including
                # the large synced Postman collection on Windows.
                out = tempfile.NamedTemporaryFile(mode="w", encoding="utf-8", newline="\n", dir=path.parent, delete=False)
                temporary = Path(out.name)
                try:
                    with out:
                        out.write(text)
                    try:
                        temporary.replace(path)
                    except PermissionError as error:
                        if getattr(error, "winerror", None) != 5 or not path.is_file():
                            raise
                        # A synced Windows file can reject replacement and truncate-on-open.
                        with path.open("r+b") as existing_file:
                            existing_file.write(temporary.read_bytes())
                            existing_file.truncate()
                finally:
                    temporary.unlink(missing_ok=True)
    if check and changed:
        raise SystemExit("Contract drift: " + ", ".join(changed))
    events = sum(len(c["events"]) for c in SERVICES.values())
    print(f"{total} domain-service routes; {events} event schemas; " + ("verified" if check else "generated"))


if __name__ == "__main__":
    main()
