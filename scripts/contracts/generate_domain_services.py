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
import account_links
import account_recovery
import ast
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
ORDER_PREFERENCE = {"order_id":UUID, "version":{"type":"integer","minimum":0}, "decision":{"enum":["GRANT","REVOKE"]}, "channel":{"enum":["IN_APP","NONE"]}, "expires_at":TIME, "link_order_id":UUID}
S, I, B = {"type": "string"}, {"type": "integer"}, {"type": "boolean"}
CHECKOUT_ADDRESSES = {"type":"object", "additionalProperties":False, "required":["payer_address_ref","recipient_address_ref","region"], "properties":{"payer_address_ref":UUID,"recipient_address_ref":UUID,"region":{"type":"string","pattern":"^[A-Z]{2}(-[A-Z0-9]{1,3})?$"}}}
PRICE_TIERS = {"type":"array","minItems":1,"maxItems":100,
    "items":{"type":"object","properties":{"through_qty":S,"unit_price_minor":{"type":"integer","minimum":1}},
             "additionalProperties":False,"required":["unit_price_minor"]}}
PRICE_AUDIENCES = {"type":"array","maxItems":50,"items":{"type":"object",
    "properties":{"warehouse_id":UUID,"prior_order_id":UUID,"completed_orders":{"type":"integer","minimum":1,"maximum":1000},"tiers":PRICE_TIERS},
    "required":["tiers"],"oneOf":[{"required":[key]} for key in ("warehouse_id","prior_order_id","completed_orders")],"additionalProperties":False}}
LEGAL_EVIDENCE_TYPES = {"type":"array","minItems":1,"maxItems":10,"items":{"type":"string","enum":["IDENTITY_DOCUMENT","CONTACT_ADDRESS","WORK_DETAILS","BUSINESS_REGISTRATION_DOCUMENT","REGISTERED_ADDRESS","BENEFICIAL_OWNERS","AUTHORIZED_REPRESENTATIVES","SIGNATORY_AUTHORITY","PROPRIETOR_IDENTITY","PARTNERSHIP_AGREEMENT","CONSTITUTION_DOCUMENT","JURISDICTION_AUTHORITY","TAX_REGISTRATION","BUSINESS_LICENCE","BANK_CONFIRMATION"]}}
WORKSPACE_EVIDENCE_TYPES = {**LEGAL_EVIDENCE_TYPES, "items": {"type":"string","enum":LEGAL_EVIDENCE_TYPES["items"]["enum"]+["PRODUCT_PROVENANCE", "COMMERCIAL_PERMIT", "FACILITY_DOCUMENT", "EQUIPMENT_DOCUMENT", "PRODUCT_CERTIFICATION", "PRODUCT_SAFETY", "TRADE_QUALIFICATION", "WORK_EXPERIENCE", "TRADE_REFERENCE", "PORTFOLIO", "TRADE_LICENCE", "CREW_CREDENTIAL", "TRADE_INSURANCE", "TRADE_CERTIFICATION", "TRADE_EQUIPMENT"]}}
UUIDS = {"type": "array", "items": UUID, "maxItems": 20}
PROJECT_PHOTO = {"request_id": UUID, "booking_id": UUID, "report_digest": {"type": "string", "pattern": "^[a-f0-9]{64}$"},
                 "phase": {"type": "string", "enum": ["BEFORE", "AFTER"]}, "index": {"type": "integer", "minimum": 0, "maximum": 7}}
CUSTOMER_RFQ = {"products":{"type":"array","minItems":1,"maxItems":20,"items":{"type":"object","properties":{"product_id":UUID,"product_version":I},"required":["product_id","product_version"],"additionalProperties":False}},"region":S,"unit":S,"quantity":S,"budget_minor":I,"deadline":TIME,"due_at":TIME}
FACTORY_ORDER = {"product_id":UUID,"product_version":I,"sku_id":UUID,"quantity":S,"unit":S,"brief":S}
FACTORY_DESIGN = {"version":I,"width_mm":I,"height_mm":I,"depth_mm":I,"material":S,"finish":S,"design":S,"sample_reference":S}
FACTORY_MATERIAL = {"type":"object","properties":{"lot_id":UUID,"unit":S,"quantity":S,"cost_minor":I},
                    "required":["lot_id","unit","quantity","cost_minor"],"additionalProperties":False}
FACTORY_APPROVAL = {"version":I,"digest":S}
FACTORY_REASON = {"version":I,"reason":S}
POS_LINE = {"product_id":UUID,"product_version":I,"variant_id":UUID,"lot_id":UUID,"unit":S,"quantity":S,"subtotal_minor":I}
POS_CART = {"discount_minor":I,"included_tax_minor":I,"tax_basis":S,"device_id":UUID,"shift_id":UUID,"local_id":UUID,"occurred_at":TIME,"amount_minor":I,"currency":{"const":"NGN"},
            "lines":{"type":"array","minItems":1,"maxItems":50,"items":{"type":"object","properties":POS_LINE,"required":list(POS_LINE),"additionalProperties":False}}}
SAFETY_CHECK = {field:{"type":"string","enum":["YES","NO","UNKNOWN"]} for field in ("immediate_danger","hazard_present","safe_access")}
DISPATCH_AREA = {"type":"object","required":["lat_e1","lon_e1"],"additionalProperties":False,
    "properties":{"lat_e1":{"type":"integer","minimum":-900,"maximum":900},"lon_e1":{"type":"integer","minimum":-1800,"maximum":1800}}}
STAFF_PERMISSIONS = {"type": "array", "minItems": 1, "uniqueItems": True,
    "items": {"enum": ["VENDOR_CASHIER", "VENDOR_WAREHOUSE", "VENDOR_REPORTS", "VENDOR_PRICING",
                       "ARTISAN_FIELD", "ARTISAN_REPORTS", "COMBINED_REPORTS"]}}
COMPONENT_FEES = {"type": "array", "items": {"type": "object", "additionalProperties": False,
    "required": ["component", "bearer", "base", "contract_ref", "rate"],
    "properties": {"component": S, "bearer": {"const": "BENEFICIARY"}, "base": {"const": "COMPONENT_GROSS"},
        "contract_ref": S, "rate": {"type": "object", "additionalProperties": False, "required": ["bps", "rounding"],
            "properties": {"bps": {"type": "integer", "minimum": 1, "maximum": 10000},
                "cap_minor": {"type": "integer", "minimum": 0}, "rounding": {"type": "string", "enum": ["DOWN", "HALF_UP", "UP"]}}}}}}
COMPONENT_TAXES = json.loads(json.dumps(COMPONENT_FEES))
COMPONENT_TAXES["items"]["properties"]["bearer"]["const"] = "PAYER"
COMPONENT_TAXES["items"]["properties"]["rate"]["properties"]["bps"]["minimum"] = 0
for collection in (COMPONENT_FEES,COMPONENT_TAXES):
    collection["items"]["properties"]["category_rates"]={"type":"array","maxItems":100,
        "items":{"type":"object","additionalProperties":False,"required":["category_key","rate"],
        "properties":{"category_key":{"type":"string","maxLength":200,"pattern":"^(vendor|artisan)/[a-z0-9][a-z0-9-]*/[a-z0-9][a-z0-9-]*$"},"rate":COMPONENT_TAXES["items"]["properties"]["rate"]}}}
JOB_ITEM = {"kind":{"enum":["LABOUR","MATERIAL","CALL_OUT","EQUIPMENT","TRANSPORT","DISCOUNT"]},
 "description":S,"brand":S,"grade":S,"quantity":I,"unit":S,"unit_minor":I}
JOB_ESTIMATE = {"milestone":{"type":"string","minLength":3,"maxLength":160},"steps":{"type":"array","maxItems":16,"uniqueItems":True,"items":{"type":"string","minLength":3,"maxLength":160}},"warranty_days":{"type":"integer","minimum":0,"maximum":36500},"scope":S,"warranty_terms":S,"exclusions":S,"starts_at":TIME,"time_zone":S,
 "duration_minutes":I,"valid_until":TIME,"lines":{"type":"array","minItems":1,"maxItems":40,
 "items":{"type":"object","properties":JOB_ITEM,"required":["kind","description","quantity","unit","unit_minor"],"additionalProperties":False}}}
CONFLICT_DECLARATION = {"resource_id":UUID,"version":I,"relationship":{"type":"string","enum":["NONE","FAMILY","FINANCIAL","EMPLOYMENT","OWNERSHIP","OTHER"]}}
JOB_ADDONS = {"type":"array","minItems":1,"maxItems":2,"uniqueItems":True,"items":{"type":"object","additionalProperties":False,"required":["name","additional_minutes","lines"],"properties":{
    "name":{"type":"string","minLength":3,"maxLength":160},"additional_minutes":{"type":"integer","minimum":0,"maximum":10080},"lines":{**JOB_ESTIMATE["lines"],"maxItems":10,"items":{**JOB_ESTIMATE["lines"]["items"],"properties":{**JOB_ITEM,"kind":{"enum":["LABOUR","MATERIAL"]}}}}}}}
JOB_TRIAGE = {"type":"object","additionalProperties":False,"required":["assessment_mode","responsible_payer","payer_confirmed","safe_for_visit"],"properties":{
    "assessment_mode":{"enum":["ON_SITE","REMOTE_FIRST","DISPATCH"]},"responsible_payer":{"const":"CUSTOMER"},
    "payer_confirmed":{"const":True},"safe_for_visit":{"const":True},"asset_model":{"type":"string","maxLength":100},
    "asset_serial":{"type":"string","minLength":2,"maxLength":80},"fault_history":{"type":"string","maxLength":500},
    "media_ids":{"type":"array","maxItems":4,"items":UUID,"uniqueItems":True},"share_with_assigned_lead":B}}
VISIT_WORK = {"type":"object","additionalProperties":False,"required":["steps"],"properties":{
    "steps":{"type":"array","minItems":1,"maxItems":16,"items":{"type":"object","additionalProperties":False,"required":["name","status"],
        "properties":{"name":S,"status":{"enum":["DONE","PENDING","BLOCKED"]}}}},
    "materials":{"type":"array","maxItems":32,"items":{"type":"object","additionalProperties":False,
        "required":["name","unit","supplied","used","remaining"],"properties":{"name":S,"unit":S,"supplied":I,"used":I,"remaining":I}}},
    "receipt_attached":{"type":"boolean"},"test_result":S,"cleanup":S}}
SERVICE_DRAFT = {"safety_document_refs":UUIDS,"workspace_id":UUID,"service_type_id":UUID,"schema_version":I,"scope":S,"exclusions":S,
    "materials":S,"booking_conditions":S,"warranty_terms":S,"price_model":S,"rate_minor":I,"currency":{"const":"NGN"},
    "capacity":I,"service_areas":{"type":"array","items":S},"mode":S,"attributes":{"type":"object"}}
PRODUCT_OPTIONS={"type":"object","additionalProperties":False,"required":["kind"],"properties":{
    "kind":{"enum":["STANDARD","BUNDLE","SAMPLE","ACCESSORY","ALTERNATIVE"]},"gtin":S,"model":S,"finish":S,"colour":S,"size":S,
    "compatibility":S,"contents":{"type":"array","maxItems":30,"items":S}}}
PRODUCT_DRAFT = {
    "inspection_certificate_id": {**UUID,"description":"Choose a private certification_refs document for inspection review. Required by INSPECTION and for non-new goods at elevated or restricted risk."},
    "supply":{"type":"object","additionalProperties":False,"required":["backorder","lead_days"],"properties":{
        "backorder":{"enum":["DENY","REQUEST_QUOTE"]},"lead_days":{"type":"integer","minimum":0,"maximum":730},"handling":S,"restrictions":S}},
    "return_window_days":{"type":"integer","minimum":0,"maximum":36500},
    "allow_warranty_handover":B,"allow_warranty_transfer":B,"warranty_days":{"type":"integer","minimum":0,"maximum":36500},"warranty_issuer":{"type":"string","maxLength":160},
    "region": S, "delivery_terms": S, "return_terms": S, "warranty_terms": S,
    "workspace_id": UUID, "category_type_id": UUID, "schema_version": I, "media_ids": UUIDS,
    "title": S, "description": S, "currency": {"type": "string", "enum": ["NGN"]},
    "attributes": {"type": "object"}, "listing_modes": {"type": "array", "items": S, "uniqueItems": True},
    "variants": {"type": "array", "minItems": 1, "maxItems": 100, "items": {
        "type": "object", "properties": {"id": UUID, "sku": S, "label": S, "price_minor": I,"options":PRODUCT_OPTIONS,
        "characteristics":{"type":"object","description":"Use the same set of variant_fields from the product schema for every SKU. Values are fixed when a SKU is issued.",
        "properties":{**{k:{"type":"string","maxLength":80} for k in ("colour","style","upholstery","configuration","mattress_size")},
        **{k:{"type":"number"} for k in ("width_mm","height_mm","depth_mm")},"seating_capacity":{"type":"integer","minimum":1}},"additionalProperties":False}},
        "required": ["sku", "label", "price_minor"], "additionalProperties": False}},
}

CRM_DETAILS = {"type":"object","additionalProperties":False,"required":["label","channel"],
    "properties":{"label":S,"organization":S,"group":S,"email":S,"phone":S,"channel":{"enum":["NONE","EMAIL","PHONE"]}},
    "anyOf":[{"required":["email"]},{"required":["phone"]}]}

SUPPLY_LINE = {"type_id":UUID,"specification":S,"quantity":S,"unit":S,"due_at":TIME,
    "allowed_brands":{"type":"array","items":S,"maxItems":25},"allowed_grades":{"type":"array","items":S,"maxItems":25},
    "replenishment_id":UUID,"replenishment_version":I}
SUPPLY_LINES = {"type":"array","minItems":1,"maxItems":40,"items":{"type":"object","properties":SUPPLY_LINE,
    "required":["type_id","specification","quantity","unit","due_at"],"additionalProperties":False,
    "dependentRequired":{"replenishment_id":["replenishment_version"],"replenishment_version":["replenishment_id"]}}}

MANPOWER_QUOTE = {"version":I,"shift_ids":{"type":"array","maxItems":20,"uniqueItems":True,"items":UUID},"estimate":{"type":"object","properties":JOB_ESTIMATE,"required":[k for k in JOB_ESTIMATE if k not in ("warranty_days","steps","milestone")],"additionalProperties":False},"alternatives":{"type":"array","maxItems":2,"uniqueItems":True,"items":{"type":"object","properties":JOB_ESTIMATE,"required":[k for k in JOB_ESTIMATE if k not in ("warranty_days","steps","milestone")],"additionalProperties":False}}}

def supply_terms(direct):
    fields = {"quantity":S,"unit_minor":I,"tax_per_unit_minor":I,"shipping_per_unit_minor":I,
        "brand":S,"grade":S,"lead_days":I,"warranty":S,"terms":S,"expires_at":TIME,
        "basis":{"enum":["PRODUCTION","SCHEDULED_SUPPLY"] if direct else ["PRODUCTION","SCHEDULED_SUPPLY","STOCK"]}}
    if not direct:
        fields.update(product_id=UUID,sku_id=UUID,product_version=I)
    else:
        fields["supplier_price_id"] = UUID
    return {"type":"object","properties":fields,"required":[k for k in fields if k!="supplier_price_id"],"additionalProperties":False}

EMAIL = {"type": "string", "format": "email", "maxLength": 254}
PHONE = {"type": "string", "pattern": "^\\+[1-9][0-9]{7,14}$", "description": "International (E.164) form, such as +2348012345678."}
CODE = {"type": "string", "pattern": "^[0-9]{6}$"}
RECOVERY = {step[0]: step for step in account_recovery.STEPS}
ACCOUNT = [
    ("POST", "/auth/register", "public", "Start an account of this domain with an email address and a phone number (no privileged role is self-granted). A one-time code goes to the email address; the account exists once /auth/otp/verify accepts it. The answer never says whether the address already has an account.", {"email": EMAIL, "phone": PHONE, "display_name": S}, 202),
    ("POST", "/auth/login", "public", "Ask for a one-time sign-in code by email, or by SMS to a confirmed phone number. There are no passwords. The answer is the same for unknown and suspended accounts.", {"email": EMAIL, "phone": PHONE}, 202),
    ("POST", "/auth/otp/verify", "public", "Exchange a one-time code for access and refresh tokens. A code works once, for ten minutes and five attempts.", {"challenge_id": UUID, "code": CODE}, 200),
    ("POST", "/auth/refresh", "public", "Rotate the refresh token (reuse revokes the session).", {"refresh_token": S}, 200),
    ("GET", "/me", "account", "The authenticated account of this domain.", None, 200),
    ("POST", "/auth/logout", "account", "Sign out of this device. The other devices stay signed in.", None, 204),
    ("POST", "/auth/contact", "account", "Confirm the phone number given at registration, or move to a new phone number or email address. Needs a sign-in from the last 15 minutes. A code goes to the new address or number.", {"email": EMAIL, "phone": PHONE}, 202),
    ("POST", "/auth/contact/verify", "account", "Confirm the new contact point with its code. Every other session ends and the previous email address is told.", {"challenge_id": UUID, "code": CODE}, 204),
] + [("POST", path, "public", note, body["properties"], status) for path, _, note, body, _, status in account_recovery.STEPS]
LINKS = {(step[0], step[1]): step for step in account_links.STEPS}
# Vendor & Artisan describes its own routes for these.
SESSIONS = [
    ("GET", "/auth/sessions", "account", "The devices where I am signed in, this one first.", None, 200),
    ("DELETE", "/auth/sessions/{id}", "account", "Sign out of one of my devices.", None, 204),
    ("POST", "/auth/logout-all", "account", "Sign out of every device, this one too.", None, 204),
]
LINK_ACCOUNT = [(method, path, "account", note, body["properties"] if body else None, status) for method, path, _, note, body, _, status, _, _ in account_links.STEPS]
STEP_UP = [
    ("POST", "/auth/step-up/challenge", "account", "Send a code to confirm that it is you before a sensitive action. It goes to the confirmed email address or phone number.", None, 202),
    ("POST", "/auth/step-up", "account", "Confirm the session with that code for the next 15 minutes.", {"challenge_id": UUID, "code": CODE}, 204),
]


def account_routes(cfg):
    """The shared account routes, less those the domain documents itself."""
    own = {(m, p) for m, p, *_ in cfg["routes"]}
    # Staff accounts are never linked with anybody's own accounts.
    shared = ACCOUNT + (SESSIONS if cfg["service"] in ("admin-service", "marketplace-service") else []) + ([] if cfg["service"] == "admin-service" else LINK_ACCOUNT) + (STEP_UP if cfg["service"] == "marketplace-service" else [])
    return [r for r in shared if (r[0], r[1]) not in own]

SERVICES = {
    "marketplace": {
        "service": "marketplace-service", "folder": "01 Marketplace", "role": "CUSTOMER", "glob": "services/marketplace-service/internal/customer/*.go",
        "title": "Marketplace customer API",
        "description": "Customer accounts, discovery over Marketplace's listing projection, and checkout journeys orchestrated through the owning services. Marketplace never decides price, stock, reservation, confirmation or money: quotes, holds and reservations are Business decisions, collection is a Business request to the Payment Service, and the customer pays on the Payment intent's hosted checkout (GET /api/v1/payments/payment-intents/{id}).",
        "routes": [
            ("GET", "/listings", "public", "Search Business supply by default or verified personal listings with source=OWNER.", None, 200),
            ("GET", "/listings/{id}", "public", "Read a Business listing and projected calendar or an Owner publication with a current signed authority check.", None, 200),
            ("GET", "/listings/{id}/passport", "public", "Verified public records of the property behind a live listing, read from its holder's service now. A record is no guarantee of title.", None, 200),
            ("GET", "/passports/{grant_id}", "actor", "Read a property passport whose holder gave you access. Access ends with the grant.", None, 200),
            ("GET", "/passports/{grant_id}/components/{component_id}/report", "actor", "Open the signed report behind a record of a shared passport.", None, 200),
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
            ("POST", "/commerce-carts", "actor", "Add a current variant without reserving inventory. Optionally specify requested_unit to convert an exact quantity into the sale unit.", {"product_id":UUID,"product_version":I,"variant_id":UUID,"quantity":S,"requested_unit":S}, 201),
            ("PATCH", "/commerce-carts/{id}", "actor", "Change the variant or quantity at a known version. Optionally specify requested_unit to convert an exact quantity into the sale unit.", {"product_id":UUID,"product_version":I,"variant_id":UUID,"quantity":S,"requested_unit":S,"version":I}, 200),
            ("DELETE", "/commerce-carts/{id}", "actor", "Remove an owned selection.", None, 200),
            ("GET", "/combined/packages", "actor", "Browse published supply and installation packages.", None, 200),
            ("POST", "/combined/quotes", "actor", "Quote one package version, property and installation slot for an independent buyer checkout.", {"package_id":UUID,"package_version":I,"slot_id":UUID,"property_type":S}, 201),
            ("POST", "/combined/holds", "actor", "Reserve quoted stock and installation together.", {"version":I,"quote_digest":S}, 200),
            ("POST", "/combined/confirm", "actor", "Accept the reviewed goods and labour fee and tax breakdown. Payment requires separate explicit consent.", {"version":I,"digest":S,"collect_in_person":B}, 200),
            ("POST", "/combined/cancel", "actor", "Release both unpaid reservations.", {"version":I}, 200),
            ("GET", "/combined/transactions/{id}", "actor", "Read the buyer's package checkout, seller order and booking states.", None, 200),
            ("POST", "/combined/transactions/{id}/installation-review", "actor", "Request independent review of unstarted package labour after eligibility loss. Preserve the goods and shipment.", {"booking_id":UUID,"amount_minor":I,"request_refund":{"const":True,"type":"boolean"}}, 202),
            ("POST", "/combined/transactions/{id}/release", "actor", "Authorize release of the exact net installer earnings after accepting the work report. Goods earnings remain separate.", {"booking_id":UUID,"report_digest":{"type":"string","minLength":64,"maxLength":64},"amount_minor":I,"authorize_release":B}, 200),
            ("GET", "/commerce-checkouts", "actor", "Resume up to 50 current goods checkouts for this buyer, with reservations first.", None, 200),
            ("POST", "/commerce-checkouts", "actor", "Snapshot selected cart lines for an independent goods checkout.", {"cart_line_ids":{**UUIDS, "maxItems":50}}, 201),
            ("GET", "/commerce-checkouts/{id}", "actor", "Read a private checkout and any time-limited product subtotal.", None, 200),
            ("POST", "/commerce-checkouts/{id}/quote", "actor", "Check current Vendor stock, product terms and tiers for an NGN product subtotal excluding tax and delivery. Optional coupons map variant IDs to codes. No reservation or payment.", {"version":I,"coupons":{"type":"object","maxProperties":50,"additionalProperties":S}}, 200),
            ("POST", "/commerce-checkouts/{id}/pay", "actor", "Authorize one hosted collection for the precise accepted quote and seller orders.", {"acceptance_id":UUID,"digest":S,"amount_minor":I,"authorize_payment":B}, 200),
            ("POST", "/commerce-checkouts/{id}/release", "actor", "Authorize release of the exact accepted shipment earnings after settlement. Excludes returns.", {"shipment_id":UUID,"authorize_release":B,"amount_minor":I}, 200),
            ("GET", "/commerce-checkouts/{id}/receipt", "actor", "Read the buyer receipt, settlement, reversals and confirmed refund amounts from Payment.", None, 200),
            ("GET", "/commerce-checkouts/{id}/payment", "actor", "Recover the authorized collection and protected allocation from Payment.", None, 200),
            ("POST", "/commerce-checkouts/{id}/prepare-payment", "actor", "Lock the accepted pickup amount and verified seller authorities in Payment. Does not debit the buyer.", {"acceptance_id":UUID,"digest":S,"amount_minor":I}, 200),
            ("POST", "/commerce-checkouts/{id}/replacements", "actor", "Confirm in-person replacement with its batch and exact serial for serialized stock.", {"return_id":UUID,"version":I,"batch":S,"serial":{"type":"string","minLength":2,"maxLength":100},"code":S}, 200),
            ("POST", "/commerce-checkouts/{id}/order-disputes", "actor", "Open a paid line dispute, appeal a rejection or acknowledge an accepted resolution. No authority to transfer money.", {"order_id":UUID,"line_id":UUID,"order_version":I,"action":{"enum":["OPEN","APPEAL","ACKNOWLEDGE"]},"reason":{"enum":["QUALITY","DELIVERY","PAYMENT","WARRANTY","COUNTERFEIT","FRAUD","CONTRACT","RETURN","MIXED"]},"detail":{"type":"string","minLength":10,"maxLength":1500},"evidence_media_ids":{"type":"array","maxItems":8,"uniqueItems":True,"items":UUID},"dispute_id":UUID,"dispute_version":I}, 200),
            ("POST", "/commerce-checkouts/{id}/line-cancellations", "actor", "Request cancellation of one entire unpicked paid goods line at the original tax-inclusive amount. Requires seller acceptance and financial review.", {"order_id":UUID,"line_id":UUID,"order_version":I,"reason":{"enum":["ORDERED_IN_ERROR","NO_LONGER_NEEDED","DELIVERY_DELAY","SAFETY"]},"amount_minor":I}, 200),
            ("POST", "/commerce-checkouts/{id}/warranty-extensions", "actor", "Accept or decline the exact free extension for goods on this purchase.", {"warranty_id":UUID,"extension_id":UUID,"terms_digest":{"type":"string","pattern":"^[0-9a-f]{64}$"},"decision":{"enum":["ACCEPT","DECLINE"]}}, 200),
            ("POST", "/commerce-checkouts/{id}/warranty-handover", "actor", "Accept the exact acknowledged warranty servicing proposal from this purchase. Original issuer, coverage and dates remain unchanged.", {"warranty_id":UUID,"handover_id":UUID,"terms_digest":{"type":"string","pattern":"^[0-9a-f]{64}$"},"accept":{"type":"boolean","const":True}}, 200),
            ("GET", "/goods-schedules", "actor", "List future goods requests owned by this customer.", None, 200),
            ("POST", "/goods-schedules", "actor", "Request a backorder for an unavailable quantity, a published preorder or a recurring schedule. No hold or automatic charge.", {"model":{"enum":["BACKORDER","PREORDER","RECURRING"]},"line":{"type":"object","required":["product_id","product_version","variant_id","quantity","unit"],"additionalProperties":False,"properties":{"product_id":UUID,"product_version":I,"variant_id":UUID,"unit":S,"quantity":S}},"starts_at":{"type":"string","format":"date-time"},"occurrences":{"type":"integer","minimum":1,"maximum":52},"interval_days":{"type":"integer","minimum":0,"maximum":365}}, 201),
            ("GET", "/goods-schedules/{id}", "actor", "Read the proposed line, any substitution and exact terms before signing. See each release window and linked checkout.", None, 200),
            ("POST", "/goods-schedules/{id}/actions", "actor", "Approve the exact proposal, cancel future occurrences, or release one occurrence into ordinary checkout. Requires a separate accepted quote and payment per release.", {"action":{"enum":["ACCEPT","CANCEL","RELEASE"]},"terms_digest":{"type":"string","pattern":"^[0-9a-f]{64}$"},"occurrence":I}, 200),
            ("POST", "/commerce-checkouts/{id}/warranty-invitations", "actor", "Invite another active customer to accept only the remaining product coverage on transferable terms.", {"warranty_id":UUID,"version":I,"recipient_account_id":UUID}, 201),
            ("GET", "/product-warranties/{id}", "actor", "Read coverage as the current beneficiary or review an invitation without the original buyer's order history.", None, 200),
            ("POST", "/product-warranties/{id}/transfer", "actor", "Accept or decline the exact invitation. The original purchaser may only revoke an outstanding invitation.", {"invitation_id":UUID,"terms_digest":{"type":"string","pattern":"^[0-9a-f]{64}$"},"decision":{"enum":["ACCEPT","DECLINE","REVOKE"]}}, 200),
            ("POST", "/product-warranties/{id}/visits", "actor", "Book or decline the offered remedy window or cancel a booking as the holder.", {"claim_id":UUID,"visit_id":UUID,"claim_version":I,"decision":{"enum":["ACCEPT","DECLINE","CANCEL"]}}, 200),
            ("POST", "/product-warranties/{id}/handover", "actor", "Approve the successor servicing workspace as the current beneficiary.", {"invitation_id":UUID,"warranty_id":UUID,"handover_id":UUID,"terms_digest":{"type":"string","pattern":"^[0-9a-f]{64}$"},"accept":{"type":"boolean","const":True}}, 200),
            ("POST", "/product-warranties/{id}/claims", "actor", "Submit, appeal or accept a product remedy under an accepted warranty transfer.", {"invitation_id":UUID,"serial":{"type":"string","minLength":2,"maxLength":100},"warranty_id":UUID,"action":{"enum":["submit","appeal","accept"]},"batch":S,"detail":S,"claim_id":UUID,"version":I,"evidence_media_ids":{"type":"array","maxItems":8,"uniqueItems":True,"items":UUID}}, 200),
            ("POST", "/commerce-checkouts/{id}/claims", "actor", "Submit a product claim with covered batch and exact serial for serialized goods. For WORKMANSHIP use only the installation attached to this purchase.", {"evidence_media_ids":{"type":"array","maxItems":8,"uniqueItems":True,"items":UUID},"coverage_type":{"enum":["PRODUCT","WORKMANSHIP"]},"serial":{"type":"string","minLength":2,"maxLength":100},"warranty_id":UUID,"action":{"enum":["submit","appeal","accept"]},"batch":S,"detail":S,"claim_id":UUID,"version":I}, 200),
            ("POST", "/commerce-checkouts/{id}/returns", "actor", "Request a batch return and optionally authorize vendor pickup. Include the exact serial for serialized stock.", {"collection":{"type":"object","additionalProperties":False,"required":["starts_at","ends_at","pickup_ref","code","allow_vendor_pickup"],"properties":{"starts_at":TIME,"ends_at":TIME,"pickup_ref":UUID,"code":{"type":"string","pattern":"^[0-9a-f]{16}$","writeOnly":True},"allow_vendor_pickup":{"const":True}}},"shipment_id":UUID,"batch":S,"serial":{"type":"string","minLength":2,"maxLength":100},"quantity":S,"reason":{"type":"string","enum":["DAMAGED","INCORRECT","DEFECTIVE","INCOMPLETE","CHANGE_OF_MIND"]}}, 200),
            ("POST", "/commerce-checkouts/{id}/delivery", "actor", "Ask the seller to deliver an uncollected shipment.", {"shipment_id":UUID,"destination_ref":UUID,"region":S,"mode":{"enum":["VENDOR","KARRYAM"]},"site":{"type":"object","properties":{"starts_at":TIME,"ends_at":TIME,"loading_by":{"enum":["VENDOR","CARRIER"]},"unloading_by":{"enum":["VENDOR","CARRIER","RECIPIENT"]},"fee_payer":{"const":"VENDOR"},"instructions":{"type":"string","writeOnly":True,"minLength":3,"maxLength":500},"allow_seller_access":{"const":True}},"required":["starts_at","ends_at","loading_by","unloading_by","fee_payer","instructions","allow_seller_access"],"additionalProperties":False}}, 201),
            ("POST", "/commerce-checkouts/{id}/delegate", "actor", "Authorize a named active customer for one packed shipment until the end of the pickup window.", {"shipment_id":UUID,"delegate_ref":UUID}, 200),
            ("POST", "/commerce-checkouts/{id}/revoke-delegate", "actor", "Revoke a specific unused pickup permit for this order.", {"shipment_id":UUID,"revoke_id":UUID}, 200),
            ("POST", "/pickup-permits/{id}/inspection", "actor", "Inspect as the named recipient with the active permit and current seller code. Optional private photo and signature evidence needs both media IDs and affirmative consent.", {"photo_media_id":UUID,"signature_media_id":UUID,"confirm_signature":{"const":True},"shipment_id":UUID,"outcome":{"type":"string","enum":["ACCEPTED","SHORTAGE","DAMAGED"]},"code":{"type":"string","pattern":"^[0-9a-f]{16}$","writeOnly":True}}, 200),
            ("POST", "/commerce-checkouts/{id}/inspection", "actor", "Inspect a paid pickup with a short-lived seller code. Accept goods or report an exception without releasing funds. Optional private photo and signature evidence needs both media IDs and affirmative consent.", {"photo_media_id":UUID,"signature_media_id":UUID,"confirm_signature":{"const":True},"shipment_id":UUID,"outcome":{"type":"string","enum":["ACCEPTED","SHORTAGE","DAMAGED"]},"code":{"type":"string","pattern":"^[0-9a-f]{16}$","writeOnly":True}}, 200),
            ("GET", "/commerce-checkouts/{id}/aftercare-preference", "actor", "Read your current aftercare preference for the named order. A new preference starts at version zero.", None, 200),
            ("POST", "/commerce-checkouts/{id}/aftercare-preference", "actor", "Opt in for up to one year with channel and expiry, or revoke by order and current version. Optionally link a still-consented order at this seller. Never grants marketing or direct contact access.", ORDER_PREFERENCE, 200),
            ("GET", "/commerce-checkouts/{id}/orders", "actor", "Read the buyer's seller orders from Provider.", None, 200),
            ("POST", "/commerce-checkouts/{id}/orders", "actor", "Request seller confirmation under previously accepted terms. Does not authorize a charge.", {"acceptance_id":UUID,"digest":S}, 200),
            ("GET", "/commerce-checkouts/{id}/terms", "actor", "Review collection, seller fees and payer taxes under the current approved goods policy.", None, 200),
            ("POST", "/commerce-checkouts/{id}/accept", "actor", "Accept the exact breakdown. Choose collection or accept delivery to the reviewed recipient address. No payment or order.", {"version":I,"digest":S,"collect_in_person":B,"accept_delivery":B}, 200),
            ("GET", "/commerce-checkouts/{id}/pickup", "actor", "Read public collection points and reserved windows for held stock by origin.", None, 200),
            ("POST", "/commerce-checkouts/{id}/pickup", "actor", "Reserve capacity and optionally bind opaque payer and recipient references before delivery acceptance.", {"addresses":CHECKOUT_ADDRESSES,"version": I, "quote_digest": S, "window_ids": {"type":"array","items":UUID,"minItems":1,"uniqueItems":True}}, 200),
            ("POST", "/commerce-checkouts/{id}/hold", "actor", "Reserve all quoted goods until the quote expires. Requires the reviewed digest. No payment or order.", {"version":I,"quote_digest":S}, 200),
            ("POST", "/commerce-checkouts/{id}/cancel", "actor", "Cancel a goods checkout and release any buyer reservations.", {"version":I}, 200),
            ("GET", "/catalogue/services/{id}/slots", "public", "Available individual service appointments.", None, 200),
            ("GET", "/service-requests/{id}/clarifications", "actor", "Read private service scope questions, answers and invitation history.", None, 200),
            ("POST", "/service-requests/{id}/clarify", "actor", "Ask a scope question or answer the other party. Use question_id for replies. Price and access require separate approval.", {"version":I,"topic":{"type":"string","enum":["SCOPE","MATERIALS","EQUIPMENT","WARRANTY","TIMING","DIMENSIONS"]},"detail":{"type":"string","minLength":3,"maxLength":500},"question_id":UUID}, 200),
            ("POST", "/service-requests/safety-check", "actor", "Ask the next safety question or receive emergency guidance. No visit is booked.", {"incident":S,**SAFETY_CHECK},200),
            ("POST", "/service-requests/triage-uploads", "actor", "Start a dedicated private photo or MP4 upload for service triage.", {"filename":S,"mime_type":S,"size_bytes":I,"checksum_sha256":S}, 201),
            ("POST", "/service-requests/triage-uploads/{id}/complete", "actor", "Complete your private request upload. Wait for a clean scan before submitting.", None, 200),
            ("GET", "/service-requests/triage-uploads/{id}", "actor", "Read scan status for your private service request upload.", None, 200),
            ("GET", "/service-requests", "actor", "Read your private service requests and quote history.", None, 200),
            ("POST", "/service-requests", "actor", "Request a private trade assessment or a separately priced follow-up to completed emergency work. Private intake requires consent to share with the assigned lead.", {"triage":JOB_TRIAGE,"follow_up_booking_id":UUID,"service_id":UUID,"service_version":I,"property_type":S,"region":S,"description":S,"access_requirements":S,"deadline":TIME,"budget_minor":I,"urgent":{"type":"object","properties":{"area":DISPATCH_AREA,"safety_check":{"type":"object","properties":SAFETY_CHECK,"required":list(SAFETY_CHECK),"additionalProperties":False},"incident":S,"safe_for_visit":{"type":"boolean"},"callout_minor":I},"required":["incident","safe_for_visit","callout_minor"],"additionalProperties":False}}, 200),
            ("POST", "/service-requests/{id}/accept", "actor", "Accept the latest exact estimate and appointment.", {"version":I,"digest":S}, 200),
            ("POST", "/service-requests/{id}/cancel", "actor", "Cancel a request with reasons.", {"version":I,"reason":S}, 200),
            ("GET", "/rfqs", "actor", "Page through your own private quotation requests by descending ID.", None, 200),
            ("POST", "/rfqs", "actor", "Invite suppliers by current RFQ listing revision for a private NGN quotation. One product per vendor, matching category and unit. No checkout or payment.", CUSTOMER_RFQ, 201),
            ("GET", "/rfqs/{id}", "actor", "Read your request and current qualifying stock offers. Quotes do not reserve stock.", None, 200),
            ("POST", "/rfqs/{id}/cancel", "actor", "Cancel your open quote request with its exact version and digest.", {"version":I,"digest":S}, 200),
            ("GET", "/custom-orders", "actor", "Read buyer manufacturing orders.", None, 200),
            ("GET", "/custom-orders/{id}", "actor", "Read your order and the latest approval digest.", None, 200),
            ("POST", "/custom-orders", "actor", "Request a custom build for a published made-to-order SKU.", FACTORY_ORDER, 201),
            ("POST", "/custom-orders/{id}/decide-variation", "actor", "Accept or decline the exact proposed manufacturing change without repricing.", {**FACTORY_APPROVAL,"accept":B}, 200),
            ("POST", "/custom-orders/{id}/approve-design", "actor", "Approve exact measurements, design and sample.", FACTORY_APPROVAL, 200),
            ("POST", "/custom-orders/{id}/accept", "actor", "Accept the current quote.", FACTORY_APPROVAL, 200),
            ("POST", "/custom-orders/{id}/inspect", "actor", "Accept the inspected goods before the factory records output.", FACTORY_APPROVAL, 200),
            ("POST", "/custom-orders/{id}/defects", "actor", "Report a defect for rework.", FACTORY_REASON, 200),
            ("GET", "/custom-orders/{id}/deposit", "actor", "Review the agreed manufacturing advance, tax, fee and Payment policy.", None, 200),
            ("GET", "/custom-orders/{id}/balance", "actor", "Review the agreed manufacturing balance, tax, fee and Payment policy.", None, 200),
            ("POST", "/custom-orders/{id}/deposit", "actor", "Authorize the reviewed advance. Only Payment can collect it.", {"version":I,"deposit_minor":I,"amount_minor":I,"authorize_payment":{"const":True},"agreement_digest":S,"terms_digest":S}, 200),
            ("POST", "/custom-orders/{id}/balance", "actor", "Authorize the reviewed balance. Only Payment can collect it.", {"version":I,"deposit_minor":I,"amount_minor":I,"authorize_payment":{"const":True},"agreement_digest":S,"terms_digest":S}, 200),
            ("POST", "/custom-orders/{id}/deposit/status", "actor", "Read the advance and allocate a verified payment exactly once.", None, 200),
            ("POST", "/custom-orders/{id}/balance/status", "actor", "Read the balance and allocate a verified payment exactly once.", None, 200),
            ("POST", "/custom-orders/{id}/receive", "actor", "Confirm physical delivery with a one-time seller code.", {"version":I,"code":{"type":"string","pattern":"^[0-9a-f]{16}$","writeOnly":True}}, 200),
            ("POST", "/custom-orders/{id}/installation", "actor", "Link a separately confirmed Artisan appointment for the same buyer.", {"version":I,"booking_id":UUID}, 200),
            ("POST", "/custom-orders/{id}/claim", "actor", "Open a warranty claim within the pinned warranty window.", FACTORY_REASON, 200),
            ("POST", "/custom-orders/{id}/return", "actor", "Request return review under the original return window.", FACTORY_REASON, 200),
            ("POST", "/custom-orders/{id}/dispute", "actor", "Dispute a proposed product remedy.", FACTORY_REASON, 200),
            ("POST", "/custom-orders/{id}/resolve", "actor", "Acknowledge the completed remedy.", FACTORY_REASON, 200),
            ("POST", "/custom-orders/{id}/cancel", "actor", "Cancel before production.", FACTORY_REASON, 200),
            ("GET", "/pos-charges/{id}", "actor", "Review the register seller, basket, tax and effective Payment policy.", None, 200),
            ("POST", "/pos-charges/{id}", "actor", "Authorize one online register charge from the delegated Marketplace wallet.", {"payment_id":UUID,"terms_digest":S,"amount_minor":I,"authorize":{"const":True}},200),
            ("POST", "/pos-charges/{id}/status", "actor", "Reconcile a verified collection and read register receipt status.", None, 200),
            ("POST", "/pos-charges/{id}/release", "actor", "Confirm handover against a funded receipt to release register earnings.", {"payment_id":UUID,"terms_digest":S,"amount_minor":I,"authorize":{"const":True}},200),
            ("GET", "/service-bookings/{id}/payment", "actor", "Review labour, materials, call-out, tax, fees and visit policy.", None, 200),
            ("POST", "/service-bookings/{id}/payment", "actor", "Pay one accepted visit from the delegated Marketplace wallet.", {"payment_id":UUID,"terms_digest":S,"amount_minor":I,"authorize":{"const":True}}, 200),
            ("POST", "/service-bookings/{id}/payment/schedule", "actor", "Schedule one accepted recurring visit against the buyer's funded wallet. Payment chooses the pool when pool_id is left out. No subsequent visits are authorized.", {"payment_id":UUID,"terms_digest":S,"amount_minor":I,"currency":{"const":"NGN"},"pool_id":UUID,"deduct_at":{"type":"string","format":"date-time"},"expires_at":{"type":"string","format":"date-time"},"authorize":{"const":True}}, 200),
            ("GET", "/service-period-payments/{id}", "actor", "Review the buyer's payment by its original identifier.", None, 200),
            ("POST", "/service-period-payments/{id}/cancel", "actor", "Cancel an unprocessed service-period approval without cancelling the underlying appointment.", {"booking_id":UUID}, 200),
            ("POST", "/service-bookings/{id}/payment/status", "actor", "Read settlement and reconcile verified visit allocations.", None, 200),
            ("POST", "/service-bookings/{id}/payment/release", "actor", "Release funded visit lines against accepted report evidence.", {"payment_id":UUID,"terms_digest":S,"amount_minor":I,"authorize":{"const":True}}, 200),
            ("POST", "/service-bookings/{id}/visit/authorize", "actor", "Record visit action authorize.", {"version":I,"code":S}, 200),
            ("POST", "/service-bookings/{id}/visit/revoke", "actor", "Record visit action revoke.", {"version":I}, 200),
            ("POST", "/service-bookings/{id}/visit/no-show", "actor", "Record visit action no-show.", {"version":I,"detail":S}, 200),
            ("POST", "/service-bookings/{id}/visit/accept", "actor", "Record visit action accept.", {"version":I,"detail":S,"digest":S}, 200),
            ("POST", "/service-bookings/{id}/visit/rework", "actor", "Record visit action rework.", {"version":I,"detail":S,"digest":S}, 200),
            ("GET", "/service-warranties", "actor", "Read your approved coverage, transfer offers and claim timelines.", None, 200),
            ("POST", "/service-warranties/{id}/actions", "actor", "Approve or decline an issuer offer, transfer coverage, file a claim or respond to a decision.", {"action":{"enum":["approve","decline","transfer","cancel_transfer","submit","appeal","accept_claim"]},"version":I,"recipient_id":UUID,"detail":S,"media_id":UUID,"claim_id":UUID,"claim_version":I}, 200),
            ("POST", "/service-bookings/{id}/claims", "actor", "Submit a workmanship claim or respond to the decision.", {"warranty_id":UUID,"action":{"enum":["submit","appeal","accept"]},"detail":S,"claim_id":UUID,"version":I}, 200),
            ("POST", "/service-bookings/{id}/visit/accept-return", "actor", "Record return visit action accept-return.", {"version":I,"detail":S,"digest":S}, 200),
            ("POST", "/service-bookings/{id}/visit/decline-return", "actor", "Record return visit action decline-return.", {"version":I,"detail":S,"digest":S}, 200),
            ("POST", "/service-bookings/{id}/visit/approve-change", "actor", "Record change order action approve-change.", {"version":I,"detail":S,"digest":S}, 200),
            ("POST", "/service-bookings/{id}/visit/raise-cap", "actor", "Increase a paused emergency booking limit by exact booked digest. Approve the work and payment separately.", {"version":I,"detail":S,"digest":S,"previous_cap_minor":I,"cap_minor":I,"authorize_cap":{"const":True}}, 200),
            ("POST", "/service-bookings/{id}/visit/decline-change", "actor", "Record change order action decline-change.", {"version":I,"detail":S,"digest":S}, 200),
            ("POST", "/service-bookings/{id}/evidence", "actor", "Request a temporary link for one photograph in your visit history.", {"version":I,"index":I}, 200),
            ("GET", "/services/{id}/price-preview","actor","Read an indicative price for a measured service, recurring visit, assessment fee or emergency callout. Quantity uses decimal text with up to three decimals. Use the published unit for measured rates. Separate acceptance is required.", None, 200),
            ("POST", "/occurrences/{id}/reschedule", "actor", "Accept the exact proposed date for your scheduled recurring appointment.", {"version":I,"detail":S,"digest":S}, 200),
            ("POST", "/occurrences/{id}/decline-reschedule", "actor", "Decline the exact change and retain the accepted date.", {"version":I,"detail":S,"digest":S}, 200),
            ("POST", "/occurrences/{id}/report-missed", "actor", "Report a missed appointment after its scheduled window ends.", {"version":I,"detail":S}, 200),
            ("GET", "/service-contracts/{id}/quote", "actor", "Read the held schedule and proposed invoice cycle before accepting.", None, 200),
            ("POST", "/service-contracts/{id}/accept", "actor", "Approve the exact held schedule and invoice quote. Optionally associate your completed maintenance checkout for the same service. Payment authorization is separate.", {"version":I,"digest":S,"contract_quote_digest":S,"maintenance_checkout_id":UUID}, 200),
            ("POST", "/service-contracts/{id}/terminate", "actor", "Stop future service visits without cancelling historical obligations.", {"version":I,"digest":S,"reason":S}, 200),
            ("GET", "/service-contracts", "actor", "Read scoped service agreements and occurrence, payment and alert states.", None, 200),
            ("GET", "/service-contracts/{id}/occurrences", "actor", "Read scoped service agreements and occurrence, payment and alert states.", None, 200),
            ("POST", "/service-contracts/{id}/pause", "actor", "Suspend entry for future service visits and revoke unused codes.", {"version":I,"digest":S,"reason":S}, 200),
            ("POST", "/service-contracts/{id}/resume", "actor", "Resume future visits without restoring old access codes.", {"version":I,"digest":S,"reason":S}, 200),
            ("POST", "/service-contracts/{id}/renew", "actor", "Link an independently accepted successor schedule without charging the buyer.", {"version":I,"digest":S,"reason":S,"next_id":UUID,"next_digest":S}, 200),
            ("GET", "/product-recalls", "actor", "Read the 100 most recent confirmed product recalls affecting your paid purchases, with push delivery status.", None, 200),
            ("GET", "/service-booking-alerts", "actor", "Read your 100 most recent service appointment alerts and channel decisions from the last 30 days.", None, 200),
            ("GET", "/service-bookings", "actor", "Read your recent booking commitments.", None, 200),
            ("GET", "/catalogue/products/{id}/related", "public", "Read eligible accessories, compatible items, alternatives and optional installation services. Each requires explicit selection.", None, 200),
            ("GET", "/catalogue/products/{id}/reviews", "public", "Read moderated product reviews and per-dimension sample counts.", None, 200),
            ("GET", "/catalogue/services/{id}/reviews", "public", "Read moderated service reviews and per-dimension sample counts.", None, 200),
            ("GET", "/risk/alerts", "actor", "Read active category restrictions affecting your in-progress purchases and jobs.", None, 200),
            ("GET", "/resident-issues/{id}/cost-share", "actor", "Current reporting tenant only. Use request_id to read the exact proposed scope and split. Owner would front the full invoice.", None, 200),
            ("POST", "/resident-issues/{id}/cost-share", "actor", "Confirm or decline the current exact allocation by digest. No wallet debit or assignment.", {"decision":{"type":"string","enum":["ACCEPTED","DECLINED"]},"digest":{"type":"string","pattern":"^[0-9a-f]{64}$"}}, 200),
            ("POST", "/resident-issues/{id}", "actor", "Report a repair to the Individual Owner using a current tenancy or checked-in stay. Use a unique issue_ref and repeat the same report to recover a receipt. No job assignment or emergency dispatch.", {"issue_ref":UUID,"relationship":{"type":"string","enum":["TENANT","GUEST"]},"priority":{"type":"string","enum":["LOW","NORMAL","HIGH","EMERGENCY"]},"category":{"type":"string","pattern":"^[A-Z][A-Z0-9_]{1,39}$"},"description":{"type":"string","minLength":3,"maxLength":1500}}, 202),
            ("GET", "/resident-visits/{id}", "actor", "Read unit service arrivals and own reviews and complaints for a signed tenancy or short-let booking. Continue while next_before is present.", None, 200),
            ("POST", "/resident-visits/{id}", "actor", "Report a visit, submit an independent public review of completed work or appeal a decision within a verified occupancy.", {"public_review":{"type":"object","required":["independent_unpaid","dimensions"],"additionalProperties":False,"properties":{"independent_unpaid":{"type":"boolean","enum":[True]},"dimensions":{"type":"object","required":["quality"],"additionalProperties":False,"properties":{k:{"type":"integer","minimum":1,"maximum":5} for k in ("quality","cost_accuracy","punctuality","communication","safety","warranty","cleanliness","workmanship","response")}}}},"command_id":UUID,"version":I,"reason":S,"detail":S,"appeal_of":UUID,"evidence_media_ids":{"type":"array","maxItems":8,"uniqueItems":True,"items":UUID}}, 202),
            ("GET", "/complaints", "actor", "Read own incidents, eligible policy references and complaints.", None, 200),
            ("POST", "/complaints", "actor", "File a complaint about a verified source relationship.", {"source_kind":{"enum":["ORDER_LINE","BOOKING","RENTAL","CUSTOM_ORDER"]},"source_id":UUID,"reason":{"enum":["QUALITY","DELIVERY","PAYMENT","WARRANTY","COUNTERFEIT","FRAUD","REVIEW","PRIVACY","CONTRACT","INSURANCE","EMERGENCY","WORKMANSHIP","RETURN","ABUSE","MIXED"]},"detail":S,"evidence_media_ids":{"type":"array","maxItems":8,"uniqueItems":True,"items":UUID}}, 202),
            ("POST", "/incidents", "actor", "Report an incident with private evidence for a verified transaction.", {"source_kind":{"enum":["ORDER_LINE","BOOKING","RENTAL","CUSTOM_ORDER"]},"source_id":UUID,"occurred_at":TIME,"reason":{"enum":["ACCIDENT","INJURY","PROPERTY_DAMAGE","LOSS","UNSAFE_WORK"]},"detail":S,"evidence_media_ids":{"type":"array","maxItems":8,"uniqueItems":True,"items":UUID}}, 202),
            ("POST", "/insurance/claims", "actor", "Request inspection, repair, replacement or indemnity under a verified policy.", {"incident_id":UUID,"policy_id":UUID,"requested_remedy":{"enum":["REPAIR","REPLACEMENT","INDEMNITY","INSPECTION"]},"detail":S,"evidence_media_ids":{"type":"array","maxItems":8,"uniqueItems":True,"items":UUID}}, 202),
            ("GET", "/insurance/claims/{id}", "actor", "Read the private claim timeline and insurer decision.", None, 200),
            ("POST", "/insurance/claims/{id}/evidence", "actor", "Add evidence before referral.", {"version":I,"detail":S,"evidence_media_ids":{"type":"array","maxItems":8,"uniqueItems":True,"items":UUID}}, 202),
            ("POST", "/insurance/claims/{id}/refer", "actor", "Freeze the claim for licensed insurer referral. External activation may be pending.", {"version":I}, 202),
            ("POST", "/insurance/claims/{id}/work-response", "actor", "Confirm or dispute evidence of completed insurer work without waiving existing rights.", {"version":I,"confirmation_digest":S,"action":{"enum":["CONFIRM","DISPUTE"]}}, 202),
            ("POST", "/insurance/claims/{id}/record-outcome", "actor", "Request decision readback. Only the insurer can determine the outcome.", {"version":I}, 202),
            ("POST", "/communications/contexts", "actor", "Request access to an existing commercial context.", {"resource_type":S,"resource_id":UUID}, 202),
            ("GET", "/communications/contexts", "actor", "List currently authorized communication contexts. Use next_before for the next page.", None, 200),
            ("POST", "/communications/contexts/{id}/consent", "actor", "Set or revoke your own voice, video and direct exchange preferences for one grant pair.", {"grant_id":UUID,"peer_grant_id":UUID,"consent_version":{"type":"integer","minimum":0},"voice":B,"video":B,"direct_exchange":B}, 202),
            ("GET", "/communications/contexts/{id}", "actor", "Read the current participant grant and verified CF Meet reference.", None, 200),
            ("POST", "/communications/contexts/{id}/participants/revoke", "actor", "Revoke your own communication grant and queue external removal.", {"grant_id":UUID}, 202),
            ("GET", "/reviews", "actor", "Read own submissions and challenge outcomes.", None, 200),
            ("POST", "/reviews", "actor", "Submit one independent, unpaid review per completed relationship. Artisan service ratings may include response.", {"source_kind":{"enum":["ORDER_LINE","BOOKING","RENTAL","CUSTOM_ORDER"]},"source_id":UUID,"dimensions":{"type":"object","required":["quality"],"additionalProperties":{"type":"integer","minimum":1,"maximum":5}},"independent":{"const":True},"detail":S}, 202),
            ("POST", "/reviews/{id}/challenge", "actor", "Appeal an adverse moderation or investigation decision.", {"detail":S}, 202),
            ("POST", "/risk/report", "actor", "Report a suspicious transaction to Admin for independent review.", {"source_kind":{"enum":["ORDER_LINE","BOOKING","RENTAL","CUSTOM_ORDER"]},"source_id":UUID,"signal":{"enum":["FAKE_VENDOR","COUNTERFEIT","UNSAFE","FALSE_STOCK","PRICE","INFLATED_QUOTE","FALSE_CREDENTIALS","FALSE_EVIDENCE","FALSE_PROGRESS","PAYMENT_DIVERSION","SUBSTITUTION","FAKE_REVIEW","DUPLICATE_REFUND","ACCOUNT_TAKEOVER"]},"detail":S,"evidence_media_ids":{"type":"array","maxItems":8,"uniqueItems":True,"items":UUID}}, 202),
            ("GET", "/equipment", "actor", "Browse inspected rental equipment. Quote a period to check availability.", None, 200),
            ("GET", "/rentals", "actor", "Read your agreements, charges and return history.", None, 200),
            ("GET", "/rentals/{id}/payment-terms", "actor", "Review the policy, tax, rent and refundable deposit before authorizing payment.", None, 200),
            ("POST", "/rentals/{id}/pay", "actor", "Accept the reviewed total. Protect the reservation before requesting a Payment intent.", {"version":I,"digest":S,"policy_id":UUID,"amount_minor":I}, 200),
            ("POST", "/rentals/{id}/sync-payment", "actor", "Refresh the signed collection outcome and allocate the rental and protected deposit after success.", None, 200),
            ("POST", "/rentals/quote", "actor", "Quote an available serial for a whole number of units. Link your confirmed licensed operator booking when required.", {"equipment_id":UUID,"starts_at":TIME,"units":I,"operator_booking_id":UUID,"package_id":UUID,"package_version":I,"destination_ref":UUID}, 200),
            ("POST", "/rentals/{id}/reserve", "actor", "Hold a quoted time interval and operator until expiry.", {"version":I,"digest":S}, 200),
            ("POST", "/rentals/{id}/cancel", "actor", "Release an unpaid quote or reservation.", {"version":I,"digest":S}, 200),
            ("POST", "/rentals/{id}/confirm", "actor", "Accept terms with Payment proof of rent and segregated deposit.", {"version":I,"digest":S,"payment_quote_id":UUID}, 200),
            ("POST", "/rentals/{id}/approve-extension", "actor", "Approve the exact revised term and charge before payment.", {"version":I,"digest":S,"extension_digest":S}, 200),
            ("POST", "/rentals/{id}/accept-replacement", "actor", "Accept the exact replacement offer, leaving original payment terms in force.", {"version":I,"digest":S,"equipment_id":UUID,"replacement_digest":S}, 200),
            ("POST", "/rentals/{id}/receive", "actor", "Acknowledge vendor delivery to the agreed site and report received condition.", {"version":I,"digest":S,"destination_ref":UUID,"detail":S}, 200),
            ("POST", "/rentals/{id}/request-early-return", "actor", "Request a shorter return deadline at the original agreed rent including paid extensions. Custody and deposit remain active.", {"version":I,"digest":S,"detail":S,"return_by":TIME,"agreed_rent_minor":I}, 200),
            ("POST", "/rentals/{id}/breakdown", "actor", "Report a breakdown and stop use.", {"version":I,"digest":S,"detail":S}, 200),
            ("POST", "/rentals/{id}/accept-damage", "actor", "Accept a specific damage proposal without moving funds.", {"version":I,"digest":S,"damage_minor":I,"detail":S}, 200),
            ("POST", "/rentals/{id}/dispute", "actor", "Dispute the assessed charge and keep the case open.", {"version":I,"digest":S,"damage_minor":I,"detail":S}, 200),
            ("POST", "/rentals/{id}/remedy", "actor", "Refer the inspected deposit for independent review.", {"version":I,"digest":S,"damage_minor":I,"detail":S}, 200),
            ("POST", "/service-bookings/hold", "actor", "Temporarily reserve a fixed-price service time.", {"service_id":UUID,"service_version":I,"property_type":S,"slot_id":UUID}, 200),
            ("POST", "/service-bookings/{id}/accept", "actor", "Accept the exact appointment terms without charging a payment source.", {"version":I,"digest":S}, 200),
            ("POST", "/service-bookings/{id}/cancel", "actor", "Cancel a future appointment or release a hold.", {"version":I,"digest":S}, 200),
            ("GET", "/catalogue/services", "public", "Search by approved alias, collection, trade, mode, region and open appointment. Ranked results require a region and no cursor. Optionally pair start bounds or coarse location coordinates and exclude an unavailable service. Return canonical category facets.", None, 200),
            ("GET", "/catalogue/services/{id}", "public", "Read public terms for a currently eligible service.", None, 200),
            ("GET", "/catalogue/storefronts", "public", "Search eligible profiles by name, approved alias, collection, role, region and category. Return canonical category facets.", None, 200),
            ("GET", "/catalogue/vendors/{id}", "public", "Read a reviewed Vendor storefront by public profile ID. Other roles are hidden.", None, 200),
            ("GET", "/catalogue/artisans/{id}", "public", "Read a reviewed Artisan profile by public profile ID. Other roles are hidden.", None, 200),
            ("GET", "/catalogue/storefronts/{id}", "public", "Read the approved public profile and its verified listing reference.", None, 200),
            ("GET", "/catalogue/storefronts/{id}/image", "public", "Read an approved profile image link. Position zero is the logo and one through twelve are gallery photographs.", None, 200),
            ("GET", "/catalogue/categories", "public", "Browse all departments, a role tree, children or canonical types by category. Navigation gives no purchase entitlement.", None, 200),
            ("GET", "/catalogue/rentals", "public", "Search inspected equipment. Send starts_at, units and rate_unit together for indicative availability. Price filters apply to the unit rate.", None, 200),
            ("GET", "/catalogue/products", "public", "Search approved listings by title, alias, collection, brand, condition, region, mode, category and availability. Return canonical category facets.", None, 200),
            ("GET", "/catalogue/products/{id}", "public", "Read current public listing terms and indicative variant prices.", None, 200),
            ("GET", "/catalogue/products/{id}/image", "public", "Read an approved product photo by current product version and position from 1 to 20.", None, 200),
            ("GET", "/artisans", "public", "Search verified and listed artisan profiles by trade, region, skill and availability. Returns public profile IDs and no contact or account details.", None, 200),
            ("GET", "/managers/{id}", "public", "One manager, read back live from property-manager-service (source LIVE: current published prices and verified badges); when the service is unreachable the projection is returned as PROJECTION_STALE_POSSIBLE.", None, 200),
            ("POST", "/personal/shortlets/quote", "actor", "Read Owner calendar and upfront price for an authenticated guest. Returns quote_id and expected_price for ten minutes. Does not reserve the dates.", {"listing_id":UUID,"check_in":DATE,"check_out":DATE,"guests":{"type":"integer","minimum":1,"maximum":100}}, 201),
            ("POST", "/personal/shortlets/bookings", "actor", "Submit this guest’s quote through Property Operations. Owner atomically checks the price and date claim. No collection or guest verification assertion.", {"quote_id":UUID}, 201),
            ("GET", "/personal/shortlets/bookings/{id}", "actor", "Read only the authenticated guest’s personal shortlet reservation from Owner.", None, 200),
            ("POST", "/personal/shortlets/bookings/{id}/cancel", "actor", "Cancel through Owner as the authenticated guest. Owner determines cancellation and refund policy.", {}, 200),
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
        "service": "artisan-service", "folder": "05 Vendor & Artisan", "legacy_folder": "05 Artisan", "public_alias": "vendor-artisan", "role": "ARTISAN", "glob": "services/vendor-artisan-service/internal/usecases/*.go",
        "title": "Vendor & Artisan API",
        "description": "Work and quote requests projected from Business. Acceptance, arrival, completion, staged Media evidence, quotes and warranties are reported to Business before the local commit. Platform-sourced Individual Owner maintenance requests are projected from maintenance.request.* events; quotes and job records go back to the owner as events.",
        "routes": [
            ("POST", "/auth/recovery", "public", "Recover only the same active identity through its existing email. Optionally request independent assistance. A review does not grant access or change the address.", {"email":{"type":"string","format":"email"},"request_review":B}, 202),
            ("POST", "/auth/recovery/verify", "public", "Revoke prior sessions and issue a new verified session.", {"challenge_id":UUID,"code":S}, 200),
            ("POST", "/auth/otp/request", "public", "Request a single-use email sign-in code for an existing account; new people use /auth/register. Returns a challenge ID and resend cooldown.", {"email": {"type": "string", "format": "email"}, "purpose": {"type": "string", "enum": ["ACCESS", "REGISTER", "LOGIN"]}}, 202),
            ("POST", "/auth/otp/verify", "public", "Exchange a valid email verification code for access and refresh tokens. Accepts codes from /auth/register, /auth/login and /auth/otp/request. New identities receive no Provider roles until approved.", {"challenge_id": UUID, "code": {"type": "string", "pattern": "^[0-9]{6}$"}}, 200),
            ("GET", "/auth/sessions", "account", "List active sessions for the authenticated account.", None, 200),
            ("DELETE", "/auth/sessions/{id}", "account", "Revoke one session owned by the authenticated account.", None, 204),
            ("POST", "/auth/logout-all", "account", "Revoke every session owned by the authenticated account.", None, 204),
            ("POST", "/auth/email-change", "account", "Request a new address code after current mailbox step-up.", {"email":{"type":"string","format":"email"}}, 202),
            ("POST", "/auth/email-change/verify", "account", "Confirm the new mailbox, and sign out all sessions.", {"challenge_id":UUID,"code":S}, 204),
            ("POST", "/auth/step-up/request", "account", "Send a short-lived verification code bound to the current session.", None, 202),
            ("POST", "/auth/step-up/verify", "account", "Verify a code for the current session. A step-up code cannot be exchanged for sign-in tokens.", {"challenge_id": UUID, "code": {"type": "string", "pattern": "^[0-9]{6}$"}}, 200),
            ("GET", "/onboarding/{id}/requirements", "account", "Read current common and category evidence, schema versions and next actions for this application.", None, 200),
            ("GET", "/onboarding/options", "account", "List the Vendor and Artisan roles and Individual and Business legal types.", None, 200),
            ("GET", "/categories", "account", "Browse role departments, child categories or name search results from the draft catalogue.", None, 200),
            ("POST", "/communications/contexts", "account", "Request access to an existing commercial context.", {"resource_type":S,"resource_id":UUID}, 202),
            ("GET", "/communications/contexts", "account", "List currently authorized communication contexts. Use next_before for the next page.", None, 200),
            ("POST", "/communications/contexts/{id}/consent", "account", "Set or revoke your own voice, video and direct exchange preferences for one grant pair.", {"grant_id":UUID,"peer_grant_id":UUID,"consent_version":{"type":"integer","minimum":0},"voice":B,"video":B,"direct_exchange":B}, 202),
            ("GET", "/communications/contexts/{id}", "account", "Read the current participant grant and verified CF Meet reference.", None, 200),
            ("POST", "/communications/contexts/{id}/participants/revoke", "account", "Revoke your own communication grant and queue external removal.", {"grant_id":UUID}, 202),
            ("GET", "/brands", "account", "Read effective product brands grouped by canonical identifiers.", None, 200),
            ("GET", "/collections", "account", "Read Admin curated collections with role and canonical identifiers.", None, 200),
            ("POST", "/category-requests", "account", "Suggest a missing type under a category or subcategory.", {"parent_id":UUID,"label":S,"reason":S}, 201),
            ("GET", "/category-requests", "account", "Read personal category requests and resolutions.", None, 200),
            ("GET", "/categories/{id}/children", "account", "Browse direct children of a catalogue UUIDv5.", None, 200),
            ("GET", "/categories/{id}/schema", "account", "Read the canonical type schema, initial review state and current approval or retirement. Draft and active policies remain distinct.", None, 200),
            ("POST", "/categories/{id}/validate", "account", "Validate draft attributes. Supply policy_version to require the current active revision and check product field restrictions. Publication requires independent checks.", {"role": S, "schema_version": I, "policy_version":I, "inspection_certificate_id":UUID, "attributes": {"type": "object"}}, 200),
            ("GET", "/units", "account", "List unit codes, dimensions, exact base factors and allowed decimal places. Pack factors come from the product.", None, 200),
            ("GET", "/vendor/transfers", "account", "Read warehouse transfers and receiving discrepancies for a workspace.", None, 200),
            ("POST", "/vendor/transfers", "account", "Request a warehouse transfer for Vendor stock with an optional arrival deadline.", {"lot_id":UUID,"destination_id":UUID,"qty":S,"unit":S,"due_at":TIME}, 201),
            ("POST", "/vendor/transfers/{id}/resolve", "account", "Use step-up to record a verified loss. The actual receipt and stock remain unchanged.", {"version":I,"reason":S}, 200),
            ("POST", "/vendor/transfers/{id}/dispatch", "account", "Debit only available source stock and put it in transit.", {"version":I}, 200),
            ("POST", "/vendor/transfers/{id}/cancel", "account", "Cancel an undispatched warehouse transfer.", {"version":I}, 200),
            ("POST", "/vendor/transfers/{id}/receive", "account", "Confirm the destination and actual receipt. Supply a reason for shortages.", {"version":I,"destination_id":UUID,"qty":S,"reason":S}, 200),
            ("POST", "/storefronts", "account", "Save an owned profile revision with an exact published listing. Version zero creates the profile.", {"workspace_id":UUID,"version":I,"listing_id":UUID,"role":{"enum":["VENDOR","ARTISAN"]},"details":{"type":"object","additionalProperties":False,"properties":{"name":S,"description":S,"region":S,"accessibility":S,"hours":S,"terms":S,"emergency":{"type":"boolean"},"experience_years":I,"team_size":I,"radius_km":I,"logo_media_id":UUID,"gallery_media_ids":{"type":"array","maxItems":12,"uniqueItems":True,"items":UUID},"link_other_role":B,"contact_preference":{"enum":["IN_APP","REQUEST_QUOTE","BOOKING"]},"showrooms":{"type":"array","maxItems":12,"items":S},"capacity":I,"languages":{"type":"array","items":S}}}}, 200),
            ("GET", "/storefronts/{id}", "account", "Preview this workspace owner's current storefront revision.", None, 200),
            ("POST", "/storefronts/{id}/submit", "account", "Check credentials and request moderation.", {"version":I}, 200),
            ("POST", "/storefronts/{id}/publish", "account", "Apply the independent Admin decision for this exact revision.", {"version":I}, 200),
            ("POST", "/storefronts/{id}/pause", "account", "Remove this revision from discovery.", {"version":I}, 200),
            ("POST", "/storefronts/{id}/archive", "account", "Archive this profile and retain its revision history.", {"version":I}, 200),
            ("GET", "/vendor/product-revisions", "account", "Review stale policy decisions, retired types and required schema upgrades.", None, 200),
            ("GET", "/vendor/products", "account", "List recent products in an owned workspace.", None, 200),
            ("GET", "/dashboard", "account", "Read an authorized workspace dashboard with time, source, role, queues, permissions and live metrics.", None, 200),
            ("PUT", "/dashboard/preferences", "account", "Remember an allowed reporting view for this account and workspace. Never grants authority.", {"workspace_id":UUID,"view":{"enum":["VENDOR","ARTISAN","ALL"]}}, 200),
            ("GET", "/vendor/analytics", "account", "Read authorized Vendor sales, inventory and operational metrics.", None, 200),
            ("GET", "/artisan/analytics", "account", "Read authorized appointments, quotes, quality and service earnings.", None, 200),
            ("GET", "/combined/analytics", "account", "Read both roles in one workspace without double counting a shared checkout.", None, 200),
            ("GET", "/combined/alerts", "account", "Read cross-role action queues, exceptions, complaints and report freshness.", None, 200),
            ("POST", "/reports/exports", "account", "Request an expiring analytics snapshot for this verified owner or staff session.", {"workspace_id":UUID,"view":{"enum":["VENDOR","ARTISAN","ALL"]},"warehouse_id":UUID,"category_key":S,"currency":{"const":"NGN"},"from":TIME,"until":TIME}, 201),
            ("GET", "/reports/exports/{id}", "account", "Download a scoped JSON export in the same active stepped-up session before expiry.", None, 200),
            ("POST", "/analytics/recommendations", "account", "Generate deterministic advisory suggestions from a scoped metric snapshot. Owners may explicitly request ranking of action counts with current optional consent. No automated decisions.", {"workspace_id":UUID,"view":{"enum":["VENDOR","ARTISAN","ALL"]},"warehouse_id":UUID,"category_key":S,"currency":{"const":"NGN"},"from":TIME,"until":TIME,"ai_ranking_consent":B}, 200),
            ("GET", "/combined/packages", "account", "Read packages in one owned workspace.", None, 200),
            ("POST", "/combined/packages", "account", "Create a versioned package for published goods and a fixed-price service. Set maintenance for a fixed maintenance visit, or supply equipment_id for one inspected rental with a separately paid operator. A separate verified installer must approve its own contract before publication.", {"maintenance":B,"equipment_id":UUID,"installer_workspace_id":UUID,"installation_terms":S,"previous_id":UUID,"workspace_id":UUID,"name":S,"cancellation_terms":S,"goods":{"type":"object","properties":{"product_id":UUID,"product_version":I,"variant_id":UUID,"unit":S,"quantity":S},"required":["product_id","product_version","variant_id","unit","quantity"],"additionalProperties":False},"service_id":UUID,"service_version":I}, 201),
            ("POST", "/combined/packages/{id}/partnership", "account", "Approve or decline a cross-workspace partnership as the proposed installer after step-up. Either owner may withdraw future offers.", {"terms_digest":{"type":"string","pattern":"^[0-9a-f]{64}$"},"action":{"enum":["ACCEPT","DECLINE","WITHDRAW"]}}, 200),
            ("GET", "/combined/installation-earnings", "account", "View pending partner booking amounts for this stepped-up installer owner.", None, 200),
            ("POST", "/combined/transactions/{id}/installation-earnings", "account", "Approve the exact installer net amount against this accepted booking with a separate verified earnings account and recent step-up.", {"booking_id":UUID,"terms_digest":{"type":"string","pattern":"^[0-9a-f]{64}$"},"net_minor":I}, 200),
            ("POST", "/combined/packages/{id}/budget", "account", "Approve one per-unit cost baseline on a draft package using a current owner step-up. This cannot initiate payment.", {"version":I,"workspace_id":UUID,"currency":{"const":"NGN"},"approve":B,"goods_cost_minor":I,"labour_cost_minor":I}, 200),
            ("POST", "/combined/packages/{id}/publish", "account", "Recheck the product, service, prices and both role grants before publication.", {"version":I}, 200),
            ("GET", "/combined/transactions/{id}", "account", "Read the seller's linked stock order and labour booking by checkout ID.", None, 200),
            ("GET", "/finance/delivery-payments", "account", "Stepped-up carrier owner reads issued freight invoice references for their designated workspace.", None, 200),
            ("GET", "/finance/delivery-payments/{id}", "account", "Preview the signed carrier company agreement and approved fee breakdown for one issued delivery payable with owner step-up.", None, 200),
            ("POST", "/finance/delivery-payments/{id}", "account", "Carrier PREPARE, seller AUTHORIZE and explicit COLLECT, CHECK or RELEASE of a separately invoiced freight charge after buyer inspection.", {"action":{"enum":["PREPARE","AUTHORIZE","COLLECT","CHECK","RELEASE"]},"terms_digest":S,"amount_minor":I}, 200),
            ("GET", "/finance/invoices", "account", "Read scoped commercial invoices and outstanding balances.", None, 200),
            ("POST", "/finance/invoices", "account", "Draft from one existing obligation. Amounts and direction are derived from that source.", {"workspace_id":UUID,"source":{"enum":["GOODS","MANUFACTURING","RENTAL","POS","SUPPLY","PURCHASE","SERVICE","CREW","DELIVERY"]},"source_id":UUID,"due_at":TIME}, 201),
            ("GET", "/finance/invoices/{id}", "account", "Read the original items, credit notes and current payment projection.", None, 200),
            ("GET", "/finance/contracts/{id}/invoices", "account", "Read individual appointments and their own invoices for an authorized service contract.", None, 200),
            ("POST", "/finance/invoices/{id}/refresh", "account", "Review an updated obligation before issue and retain the prior draft.", {"version":I,"amount_minor":I}, 200),
            ("POST", "/finance/invoices/{id}/issue", "account", "After owner step-up, issue the reviewed amount against an unchanged source.", {"version":I,"amount_minor":I}, 200),
            ("POST", "/finance/invoices/{id}/credit-note", "account", "Record a bounded, versioned credit after owner step-up. Never executes a refund.", {"version":I,"reference":S,"reason":S,"amount_minor":I,"tax_minor":I}, 200),
            ("GET", "/finance/expenses", "account", "Read recorded costs and invoice allocations.", None, 200),
            ("POST", "/finance/expenses", "account", "Record an external expense and optional invoice allocation after owner step-up.", {"workspace_id":UUID,"role":{"enum":["ARTISAN","VENDOR"]},"warehouse_id":UUID,"invoice_id":UUID,"category":{"enum":["MATERIALS","EQUIPMENT","LABOUR","DELIVERY","OVERHEAD"]},"reference":S,"detail":S,"amount_minor":I,"currency":{"const":"NGN"},"occurred_at":TIME}, 201),
            ("GET", "/finance/earnings", "account", "Receivable breakdown by role, product family and currency. No payout status inferred.", None, 200),
            ("GET", "/finance/statements", "account", "Commercial payables, receivables and recorded expenses with source and currency boundaries.", None, 200),
            ("GET", "/finance/reconciliation", "account", "Find overdue obligations, source changes and payment mismatches.", None, 200),
            ("POST", "/finance/statement-exports", "account", "Request a private statement for one role over up to 31 days after step-up. The end timestamp is exclusive.", {"workspace_id":UUID,"role":{"enum":["VENDOR","ARTISAN"]},"from":TIME,"until":TIME}, 201),
            ("GET", "/finance/statement-exports/{id}", "account", "Read a pending status or download the completed JSON snapshot within 20 minutes in the same stepped-up owner session.", None, 200),
            ("GET", "/finance/payment-outcomes", "account", "Read the last Payment-confirmed allocation outcome for an issued earnings authority after role, workspace and owner step-up checks. Refresh pending means the outcome is unknown or stale.", None, 200),
            ("GET", "/finance/wallet-readback", "account", "Read Payment allocation and payout facts for one locally bound verified earnings authority after owner step-up.", None, 200),
            ("POST", "/finance/payout-requests", "account", "Submit an exact Payment-approved payout with owner step-up. Payment independently verifies the authority, line, policy, approvals and destination.", {"workspace_id":UUID,"authority_id":UUID,"line_id":UUID,"approval_id":UUID,"payout_account_id":UUID,"amount_minor":I}, 200),
            ("GET", "/finance/fee-preview", "account", "Read the current Payment-approved component fees and taxes for an owned, unexpired NGN price preview, Artisan job quote or ready service period or staffing payment. The preview does not lock or collect funds.", None, 200),
            ("GET", "/finance/commercial-features", "account", "Read optional subscription and sponsorship availability. Core access and eligibility are independent of these options.", None, 200),
            ("GET", "/vendor/price-books/{id}", "account", "Read a specific historical price book including its original tier and audience terms.", None, 200),
            ("GET", "/vendor/coupons", "account", "List coupon references, retirement times and committed uses without disclosing codes.", None, 200),
            ("POST", "/vendor/coupons", "account", "Issue another code under the same promotion limits using a verified owner session.", {"promotion_id":UUID,"code":S}, 201),
            ("POST", "/vendor/coupons/{id}/retire", "account", "Retire a single code while retaining existing holds and paid orders.", None, 200),
            ("GET", "/vendor/promotions", "account", "Read your promotion budgets and committed uses. Codes are never returned.", None, 200),
            ("POST", "/vendor/promotions", "account", "Create a version-bound fixed NGN discount after owner step-up. A valid offer must cover the checkout hold.", {"variant_id":UUID,"product_version":I,"code":S,"minimum_minor":I,"discount_minor":I,"budget_minor":I,"max_uses":I,"per_buyer":I,"starts_at":TIME,"ends_at":TIME}, 201),
            ("POST", "/vendor/promotions/{id}/withdraw", "account", "Stop new discounts without altering previous holds.", None, 200),
            ("GET", "/conflicts/declarations", "account", "Read your own immutable conflict disclosures.", None, 200),
            ("POST", "/conflicts/declarations", "account", "Declare a relationship affecting a pending bid, project material offer or service request. A conflict excludes the affected award.", {**CONFLICT_DECLARATION,"resource_kind":{"type":"string","enum":["PURCHASE_BID","PROJECT_OFFER","SERVICE_REQUEST"]}}, 201),
            ("GET", "/vendor/project-supply", "account", "Read private material invitations, submitted prices, dispatch and receipt outcomes.", None, 200),
            ("POST", "/vendor/project-supply/{id}/bids", "account", "Offer a listed ready-stock batch against an approved material line.", {"listing_id":UUID,"listing_version":I,"variant_id":UUID,"lot_id":UUID,"amount_minor":I,"terms":S,"expires_at":TIME,"quantity":S}, 201),
            ("GET", "/project-supply/{id}/payments", "account", "Payee owner only. The approved in-app payments for this material order or trade booking, and whether you confirmed them. Send source, sponsor, grant, charge and digest to the earnings operation to confirm one.", None, 200),
            ("POST", "/project-supply/{id}/earnings", "account", "Stepped-up payee owner only. Confirm a separately approved in-app project charge against this exact material order or trade booking. No deposit, collection, external receipt or payout.", {"source_domain":{"type":"string","enum":["individual-owner","business-operations","marketplace"]},"sponsor_id":UUID,"grant_id":UUID,"charge_id":UUID,"digest":{"type":"string","pattern":"^[a-f0-9]{64}$"}}, 200),
            ("POST", "/vendor/project-supply/{id}/invoices", "account", "Issue one invoice against an exact dispatched project purchase order requiring invoice matching.", {"order_id":UUID,"version":I,"reference":UUID,"quantity":S,"amount_minor":I}, 201),
            ("POST", "/vendor/project-supply/{id}/dispatch", "account", "Dispatch a reserved site order after live approval and product checks.", {"order_id":UUID,"version":I}, 200),
            ("GET", "/vendor/price-books", "account", "Read the latest price book per SKU, including the product version on which it was set.", None, 200),
            ("POST", "/vendor/products/{id}/prices", "account", "An owner or a stepped-up company member with VENDOR_PRICING and a current approved product category can version SKU prices, wholesale eligibility, minimum quantity and selling dates. Inclusive tiers can vary by cashier branch, a collected order or a completed order threshold. Omit final through_qty for an unbounded tier.", {"sku_id": UUID, "product_version": I, "expected_version": I, "mode": {"type": "string", "enum": ["ALL_UNITS", "MARGINAL"]}, "tiers":PRICE_TIERS,"wholesale":B,"minimum_qty":S,"starts_at":TIME,"ends_at":TIME,"audiences":PRICE_AUDIENCES}, 201),
            ("POST", "/vendor/quotes/preview", "account", "Preview the general price for up to 15 minutes within its selling period. Excludes delivery, tax and Payment authorization.", {"price_book_id": UUID, "qty": S}, 201),
            ("GET", "/vendor/quotes/{id}", "account", "Read a historical price preview including expiry and tier snapshot.", None, 200),
            ("GET", "/privacy/preferences", "account", "Read consent, assistance expiry and accessible format.", None, 200),
            ("POST", "/privacy/preferences", "account", "Set consent and format. An active staff assistant may see closure progress for up to 24 hours after owner step-up.", {"version":I,"optional_consent":B,"accessible_format":{"enum":["STANDARD","PLAIN_TEXT","SCREEN_READER","LARGE_PRINT"]},"assistant_id":UUID,"assisted_until":TIME}, 200),
            ("POST", "/privacy/requests", "account", "Request an Admin-reviewed privacy action after step-up. Corrections require a display name.", {"action":{"enum":["ACCESS","EXPORT","CORRECT","RESTRICT","ERASE"]},"detail":S,"display_name":S}, 202),
            ("GET", "/privacy/requests/{id}", "account", "Read progress and owner-only blockers.", None, 200),
            ("GET", "/privacy/requests/{id}/rental-custody", "account", "Owner-only, cursor-paginated physical return obligations and archived equipment status for this closure.", None, 200),
            ("GET", "/privacy/requests/{id}/records", "account", "Read a private personal source page of up to 50 records after an approved access or export request and step-up. Use next_before for the next page.", None, 200),
            ("GET", "/privacy/requests/{id}/export", "account", "Read the personal account summary during the approved access window after step-up.", None, 200),
            ("GET", "/privacy/requests/{id}/document", "account", "Request a short-lived personal policy download during an approved export after step-up.", None, 200),
            ("POST", "/workspaces/{id}/closure-requests", "account", "Request workspace closure with current version and fresh authentication.", {"version":I,"detail":S}, 202),
            ("POST", "/privacy/requests/{id}/complete", "account", "Confirm an approved closure with step-up, financial clearance and hold readback.", {"version":I}, 200),
            ("GET", "/privacy/handovers", "account", "Read handover invitations as the successor owner.", None, 200),
            ("POST", "/privacy/requests/{id}/handovers", "account", "Arrange coordination with an eligible successor. Existing obligations remain in force.", {"kind":S,"resource_id":UUID,"successor_workspace_id":UUID}, 201),
            ("POST", "/privacy/handovers/{id}/decide", "account", "Acknowledge or decline a handover after step-up. Accept a servicing invitation only with its current warranty terms digest.", {"accept":B,"terms_digest":{"type":"string","pattern":"^[0-9a-f]{64}$"}}, 200),
            ("GET", "/insurance/policies", "account", "List own policy versions and Verification readback.", None, 200),
            ("POST", "/insurance/policies", "account", "Submit a role and category policy for verification. Employee cover requires the named worker membership.", {"workspace_id":UUID,"role":{"enum":["VENDOR","ARTISAN"]},"category_key":S,"membership_id":UUID,"cover_kind":{"enum":["PUBLIC_LIABILITY","EMPLOYEE","VEHICLE","EQUIPMENT","JOB","GOODS_IN_TRANSIT","PRODUCT","WORKMANSHIP"]},"issuer":S,"policy_number":S,"limit_minor":I,"currency":{"const":"NGN"},"exclusions":S,"starts_at":TIME,"ends_at":TIME,"media_id":UUID}, 202),
            ("POST", "/artisan/jobs/{id}/triage-evidence", "account", "Issue a temporary private link to a customer-authorized attachment for the active lead during a live access grant.", {"version":I,"index":I}, 200),
            ("GET", "/artisan/jobs/{id}/access-instructions", "account", "Only the currently authorized lead can read accepted job access instructions during the visit window and an active access grant. Property directions and contact role expire with the unused code.", None, 200),
            ("GET", "/artisan/jobs/{id}/source", "account", "Read the source and approval path for a service request or booking in the current workspace. Managed services and professional packages require current source proof.", None, 200),
            ("GET", "/artisan/jobs/{id}/field-status", "account", "Read the current safety holds and scoped observation history.", None, 200),
            ("POST", "/artisan/jobs/{id}/safety-check", "account", "Record a lead safety check on the current visit version.", {"version":I,"ppe_checked":B,"permits_checked":B,"hazards_controlled":B}, 200),
            ("POST", "/artisan/jobs/{id}/stop-work", "account", "Stop unsafe work and revoke offline authority.", {"reason":S}, 200),
            ("POST", "/artisan/jobs/{id}/clear-stop", "account", "Supervisor records mitigation with fresh authentication.", {"stop_id":UUID,"version":I,"reason":S}, 200),
            ("POST", "/artisan/jobs/{id}/offline-grants", "account", "Request a short-lived assignment and device grant.", {"device_id":UUID,"version":I}, 201),
            ("POST", "/artisan/jobs/{id}/offline-context", "account", "Read the current assignment subset for encrypted offline use. Refuse expired grants or changes of device, version or worker.", {"grant_id":UUID,"device_id":UUID}, 200),
            ("POST", "/artisan/jobs/{id}/offline-revoke", "account", "Revoke a lost, stolen or retired installation across a worker's visits for this workspace. Supervisors require fresh authentication.", {"grant_id":UUID,"reason":{"type":"string","enum":["LOST","STOLEN","RETIRED"]}}, 200),
            ("POST", "/artisan/jobs/{id}/offline-sync", "account", "Record an observation or queue stale data. CHECK_IN and CHECK_OUT accept no detail and stay pending until live confirmation.", {"grant_id":UUID,"device_id":UUID,"operation_id":UUID,"version":I,"observed_at":TIME,"kind":S,"detail":S,"media_id":UUID}, 201),
            ("POST", "/artisan/jobs/{id}/offline-review", "account", "Resolve stale offline notes. Attendance conflicts may only be dismissed.", {"record_id":UUID,"decision":S,"reason":S}, 200),
            ("POST", "/artisan/jobs/{id}/incidents", "account", "Report an incident as the owner or assigned worker.", {"occurred_at":TIME,"reason":{"enum":["ACCIDENT","INJURY","PROPERTY_DAMAGE","LOSS","UNSAFE_WORK"]},"detail":S,"evidence_media_ids":{"type":"array","maxItems":8,"uniqueItems":True,"items":UUID}}, 202),
            ("GET", "/complaints", "account", "Read own incidents, eligible policy references and complaints.", None, 200),
            ("POST", "/complaints", "account", "File a complaint about a verified source relationship.", {"source_kind":{"enum":["ORDER_LINE","BOOKING","RENTAL","CUSTOM_ORDER"]},"source_id":UUID,"reason":{"enum":["QUALITY","DELIVERY","PAYMENT","WARRANTY","COUNTERFEIT","FRAUD","REVIEW","PRIVACY","CONTRACT","INSURANCE","EMERGENCY","WORKMANSHIP","RETURN","ABUSE","MIXED"]},"detail":S,"evidence_media_ids":{"type":"array","maxItems":8,"uniqueItems":True,"items":UUID}}, 202),
            ("POST", "/incidents", "account", "Report an incident with private evidence for a verified transaction.", {"source_kind":{"enum":["ORDER_LINE","BOOKING","RENTAL","CUSTOM_ORDER"]},"source_id":UUID,"occurred_at":TIME,"reason":{"enum":["ACCIDENT","INJURY","PROPERTY_DAMAGE","LOSS","UNSAFE_WORK"]},"detail":S,"evidence_media_ids":{"type":"array","maxItems":8,"uniqueItems":True,"items":UUID}}, 202),
            ("POST", "/insurance/claims", "account", "Request inspection, repair, replacement or indemnity under a verified policy.", {"incident_id":UUID,"policy_id":UUID,"requested_remedy":{"enum":["REPAIR","REPLACEMENT","INDEMNITY","INSPECTION"]},"detail":S,"evidence_media_ids":{"type":"array","maxItems":8,"uniqueItems":True,"items":UUID}}, 202),
            ("GET", "/insurance/claims/{id}", "account", "Read the private claim timeline and insurer decision.", None, 200),
            ("POST", "/insurance/claims/{id}/evidence", "account", "Add evidence before referral.", {"version":I,"detail":S,"evidence_media_ids":{"type":"array","maxItems":8,"uniqueItems":True,"items":UUID}}, 202),
            ("POST", "/insurance/claims/{id}/refer", "account", "Freeze the claim for licensed insurer referral. External activation may be pending.", {"version":I}, 202),
            ("POST", "/insurance/claims/{id}/work-response", "account", "Confirm or dispute evidence of completed insurer work without waiving existing rights.", {"version":I,"confirmation_digest":S,"action":{"enum":["CONFIRM","DISPUTE"]}}, 202),
            ("POST", "/insurance/claims/{id}/record-outcome", "account", "Request decision readback. Only the insurer can determine the outcome.", {"version":I}, 202),
            ("GET", "/reviews", "account", "Read customer reviews, responses and applied restrictions.", None, 200),
            ("GET", "/quality/metrics", "account", "Read workspace activity and quality denominators separately by role.", None, 200),
            ("POST", "/vendor/reviews/{id}/respond", "account", "Submit a Vendor response for moderation.", {"detail":S}, 202),
            ("POST", "/artisan/reviews/{id}/respond", "account", "Submit an Artisan response for moderation.", {"detail":S}, 202),
            ("GET", "/reviews/{id}/remediations", "account", "Read the original confirmed report reference and history of corrective actions as the workspace owner.", None, 200),
            ("POST", "/reviews/{id}/remediations", "account", "Request independent verification of a changed, unpublished listing revision against a confirmed report. Supply 10 to 1500 characters per action field.", {"listing_version":I,"source_case_id":UUID,"cause":S,"correction":S,"prevention":S}, 202),
            ("POST", "/reviews/{id}/challenge", "account", "Challenge a review, removed response or restriction.", {"detail":S}, 202),
            ("GET", "/vendor/equipment", "account", "Read serial assets and their inspection and service history.", None, 200),
            ("POST", "/vendor/equipment", "account", "Register a serial against an approved rental listing and matching warehouse.", {"product_id":UUID,"product_version":I,"warehouse_id":UUID,"serial":S,"rate_unit":{"enum":["HOUR","DAY","WEEK","MONTH"]},"rate_minor":I,"currency":{"const":"NGN"},"minimum_units":I,"maximum_units":I,"deposit_minor":I,"collection_terms":S,"site_delivery_terms":S}, 201),
            ("POST", "/vendor/equipment/{id}/inspections", "account", "Record condition evidence and safety validity.", {"version":I,"media_id":UUID,"safe":B,"ends_at":TIME,"detail":S}, 200),
            ("POST", "/vendor/equipment/{id}/maintenance", "account", "Block the serial for maintenance.", {"version":I,"starts_at":TIME,"ends_at":TIME,"detail":S}, 200),
            ("GET", "/vendor/rentals", "account", "Read rental agreements for owned serials.", None, 200),
            ("POST", "/vendor/rentals/{id}/earnings", "account", "Verify and lock rental earnings excluding deposits. A property hire also requires seller step-up, approved terms and a signed source before the immutable invoice is issued.", {"version":I,"digest":S}, 200),
            ("POST", "/vendor/rentals/{id}/continuations", "account", "Offer additional charged units during an active hire. The buyer reserves the separate quote and pays the incremental rent without a second deposit.", {"version":I,"digest":S,"units":I}, 201),
            ("POST", "/vendor/rentals/{id}/extend", "account", "Propose a longer term on a held rental for separate buyer approval.", {"version":I,"digest":S,"units":I}, 200),
            ("POST", "/vendor/rentals/{id}/offer-replacement", "account", "Offer an inspected equivalent serial at the same depot with no charge change after a breakdown.", {"version":I,"digest":S,"equipment_id":UUID,"media_id":UUID,"detail":S}, 200),
            ("POST", "/vendor/rentals/{id}/dispatch", "account", "Record inspected dispatch under the agreed site-delivery terms. Await customer receipt before use.", {"version":I,"digest":S,"media_id":UUID,"detail":S}, 200),
            ("POST", "/vendor/rentals/{id}/handover", "account", "Recheck coverage, operator and protected payment before outbound inspection and handover.", {"version":I,"digest":S,"media_id":UUID,"detail":S}, 200),
            ("POST", "/vendor/rentals/{id}/report-damage", "account", "Record damage and take the rented unit out of use.", {"version":I,"digest":S,"media_id":UUID,"detail":S}, 200),
            ("POST", "/vendor/rentals/{id}/decide-early-return", "account", "Approve or decline the exact early return request. No release of equipment or funds.", {"version":I,"digest":S,"detail":S,"early_return_digest":S,"approve_early_return":B}, 200),
            ("POST", "/vendor/rentals/{id}/return", "account", "Receive a unit and record actual usage. Early or late return retains the agreed charge for review.", {"version":I,"digest":S,"usage_minutes":I,"detail":S}, 200),
            ("POST", "/vendor/rentals/{id}/inspect", "account", "Record return evidence, condition and proposed damage amount.", {"version":I,"digest":S,"media_id":UUID,"detail":S,"safe":B,"damage_minor":I}, 200),
            ("POST", "/vendor/rentals/{id}/close", "account", "Close only after Payment confirms the required deposit refund.", {"version":I,"digest":S}, 200),
            ("POST", "/vendor/pick-lists", "account", "Pick lots for a paid order. Only the owner or a current warehouse assignee at the agreed origin may pick.", {"order_id":UUID,"version":I,"line_id":UUID,"window_id":UUID,"quantity":S}, 200),
            ("POST", "/vendor/packings", "account", "Record packing by the owner or current branch worker against an active pick, with a count of 1 to 10000 packages.", {"shipment_id":UUID,"version":I,"packages":I}, 200),
            ("POST", "/vendor/orders/{id}/shipments", "account", "Pick a paid order line at the agreed origin, allocating the earliest expiring lots first.", {"version":I,"line_id":UUID,"window_id":UUID,"quantity":S}, 200),
            ("GET", "/vendor/customers", "account", "After owner step-up, read external contacts, scoped platform activity or outstanding issued receivables by transaction without account IDs.", None, 200),
            ("POST", "/vendor/customers", "account", "Record a separate external contact for a specific purpose. No platform identity or messaging permission is inferred.", {"workspace_id":UUID,"purpose":{"const":"PURCHASE_SUPPORT"},"retain_until":TIME,"evidence_ref":UUID,"details":CRM_DETAILS}, 201),
            ("GET", "/vendor/customers/{id}", "account", "Read one active scoped contact with support history.", None, 200),
            ("PATCH", "/vendor/customers/{id}", "account", "Replace contact details and communication preferences with a fresh evidence reference.", {"version":I,"evidence_ref":UUID,"details":CRM_DETAILS}, 200),
            ("POST", "/vendor/customers/{id}/notes", "account", "Record a purpose-bound support note.", {"version":I,"detail":S}, 200),
            ("POST", "/vendor/customers/{id}/consent", "account", "Restrict contact access immediately on revocation. A fresh grant cannot restore the old preferred channel.", {"version":I,"decision":{"enum":["GRANTED","REVOKED"]},"evidence_ref":UUID}, 200),
            ("POST", "/vendor/customers/{id}/export-request", "account", "Request a session-bound export of the current contact version.", {"version":I}, 201),
            ("GET", "/vendor/customers/exports/{id}", "account", "Read the short-lived JSON export from the requesting session.", None, 200),
            ("POST", "/vendor/customers/{id}/erase", "account", "Erase the local contact and notes subject to preservation holds. Independent transactions remain.", {"version":I}, 200),
            ("GET", "/artisan/customers", "account", "After owner step-up, read external contacts, scoped platform activity or outstanding issued receivables by transaction without account IDs.", None, 200),
            ("POST", "/artisan/customers", "account", "Record a separate external contact for a specific purpose. No platform identity or messaging permission is inferred.", {"workspace_id":UUID,"purpose":{"const":"SERVICE_SUPPORT"},"retain_until":TIME,"evidence_ref":UUID,"details":CRM_DETAILS}, 201),
            ("GET", "/artisan/customers/{id}", "account", "Read one active scoped contact with support history.", None, 200),
            ("PATCH", "/artisan/customers/{id}", "account", "Replace contact details and communication preferences with a fresh evidence reference.", {"version":I,"evidence_ref":UUID,"details":CRM_DETAILS}, 200),
            ("POST", "/artisan/customers/{id}/notes", "account", "Record a purpose-bound support note.", {"version":I,"detail":S}, 200),
            ("POST", "/artisan/customers/{id}/consent", "account", "Restrict contact access immediately on revocation. A fresh grant cannot restore the old preferred channel.", {"version":I,"decision":{"enum":["GRANTED","REVOKED"]},"evidence_ref":UUID}, 200),
            ("POST", "/artisan/customers/{id}/export-request", "account", "Request a session-bound export of the current contact version.", {"version":I}, 201),
            ("GET", "/artisan/customers/exports/{id}", "account", "Read the short-lived JSON export from the requesting session.", None, 200),
            ("POST", "/artisan/customers/{id}/erase", "account", "Erase the local contact and notes subject to preservation holds. Independent transactions remain.", {"version":I}, 200),
            ("POST", "/vendor/customers/{id}/receipts", "account", "Associate a receipt from the same workspace with an external contact using permission evidence.", {"version":I,"receipt_id":UUID,"evidence_ref":UUID}, 200),
            ("PATCH", "/vendor/suppliers/{id}", "account", "Correct a direct supplier profile with step-up. An optional retain_until sets a future expiry.", {"version":I,"label":S,"reference":S,"retain_until":TIME}, 200),
            ("POST", "/vendor/suppliers/{id}/erase", "account", "Erase a supplier profile after obligations and holds clear. Preserve independent procurement records.", {"version":I}, 200),
            ("POST", "/vendor/suppliers/{id}/export-request", "account", "Request a private export bound to the current supplier version, owner and session.", {"version":I}, 201),
            ("GET", "/vendor/suppliers/exports/{id}", "account", "Retrieve a short-lived private supplier profile export.", None, 200),
            ("GET", "/vendor/suppliers/{id}/prices", "account", "Read versioned supplier price entries and terms.", None, 200),
            ("POST", "/vendor/suppliers/{id}/prices", "account", "Approve a rate for a supplier, material type, unit, brand and grade. Use expected version zero to start.", {"type_id":UUID,"unit":S,"brand":S,"grade":S,"currency":{"const":"NGN"},"unit_minor":I,"terms":S,"valid_until":TIME,"expected_version":I}, 201),
            ("GET", "/vendor/suppliers/{id}/disputes", "account", "Read the owner's supplier dispute history.", None, 200),
            ("POST", "/vendor/suppliers/{id}/disputes", "account", "Report a supplier dispute or resolve the specified case before matching.", {"order_id":UUID,"order_version":I,"resolve_id":UUID,"detail":S}, 200),
            ("GET", "/vendor/suppliers", "account", "Read the direct supplier register.", None, 200),
            ("POST", "/vendor/suppliers", "account", "Register a private direct supplier with a local reference.", {"workspace_id":UUID,"label":S,"reference":S,"retain_until":TIME}, 201),
            ("GET", "/vendor/suppliers/{id}/performance", "account", "Read scoped performance for one supplier.", None, 200),
            ("GET", "/vendor/procurement/supplier-performance", "account", "Own supplier performance by platform seller or direct supplier, covering delays, discrepancies, cancellations and matching.", None, 200),
            ("GET", "/vendor/procurement/supply-agreements", "account", "Read your phased supply schedules and decisions.", None, 200),
            ("POST", "/vendor/procurement/supply-agreements", "account", "Propose a phased schedule within an approved platform order. Revisions require another agreement.", {"order_id":UUID,"order_version":I,"terms":S,"schedule":{"type":"array","minItems":1,"maxItems":40,"items":{"type":"object","properties":{"due_at":TIME,"quantity":S},"required":["due_at","quantity"],"additionalProperties":False}}}, 201),
            ("POST", "/vendor/procurement/supply-agreements/{id}/decide", "account", "As the seller, agree to or decline the proposed delivery schedule after step-up.", {"decision":{"enum":["AGREED","DECLINED"]},"reason":S}, 200),
            ("GET", "/vendor/procurement/suppliers", "account", "List private direct suppliers.", None, 200),
            ("POST", "/vendor/procurement/suppliers", "account", "Register a direct supplier without any platform verification grant.", {"workspace_id":UUID,"label":S,"reference":S,"retain_until":TIME}, 201),
            ("GET", "/vendor/procurement/rfqs", "account", "List own material requests and eligible tenders with private buyer fields omitted.", None, 200),
            ("POST", "/vendor/procurement/rfqs", "account", "Publish material lines under a capped NGN budget with owner step-up. DIRECT requests stay within the warehouse team.", {"workspace_id":UUID,"warehouse_id":UUID,"access":{"enum":["OPEN","LIMITED","PRIVATE","DIRECT"]},"deadline":TIME,"currency":{"const":"NGN"},"budget_minor":I,"invite":{"type":"array","maxItems":50,"items":UUID,"uniqueItems":True},"lines":SUPPLY_LINES}, 201),
            ("POST", "/vendor/procurement/rfqs/{id}/cancel", "account", "Close outstanding demand while preserving awarded orders.", {"version":I}, 200),
            ("GET", "/vendor/procurement/rfqs/{id}/bids", "account", "Compare current offers as buyer, or read only your own offer and private clarifications.", None, 200),
            ("POST", "/vendor/procurement/rfqs/{id}/bids", "account", "Submit or revise a priced material line with live seller proof. Use expected_version zero for a new bid.", {"line_id":UUID,"seller_id":UUID,"expected_version":I,"offer":supply_terms(False)}, 201),
            ("POST", "/vendor/procurement/rfqs/{id}/clarifications", "account", "Clarify a specific bid version privately.", {"bid_id":UUID,"version":I,"detail":S}, 200),
            ("POST", "/vendor/procurement/rfqs/{id}/withdraw", "account", "Withdraw your pending offer and record the reason.", {"bid_id":UUID,"version":I,"detail":S}, 200),
            ("POST", "/vendor/procurement/rfqs/{id}/awards", "account", "Award all or part of a line to one offer and issue a scheduled purchase order. Each offer may win once.", {"version":I,"bid_id":UUID,"bid_version":I,"quantity":S,"amount_minor":I,"reason":S}, 201),
            ("POST", "/vendor/procurement/purchase-orders/{id}/changes", "account", "The original direct purchase proposer may request a smaller quantity before delivery. Retain the current approved unit rate.", {"version":I,"quantity":S,"amount_minor":I,"reason":S}, 201),
            ("POST", "/vendor/procurement/purchase-orders/{id}/changes/decide", "account", "Approve or decline an exact direct purchase reduction as an independently authenticated owner. No change after receipt or an agreed schedule.", {"version":I,"change_id":UUID,"quantity":S,"amount_minor":I,"approve":{"type":"boolean"},"reason":S}, 200),
            ("POST", "/vendor/procurement/purchase-orders/{id}/reorder", "account", "Start a fresh direct request for a matched purchase. New supplier pricing and separate approval remain mandatory.", {"version":I,"quantity":S,"deadline":TIME,"due_at":TIME,"budget_minor":I}, 201),
            ("POST", "/vendor/procurement/purchase-orders/{id}/invoice-requests", "account", "Authorize a bounded invoice match for this order, quantity and amount. Reconciliation requires complete verified net receipts and current owner authority. No payment is executed.", {"version":I,"reference":S,"quantity":S,"amount_minor":I,"valid_until":TIME}, 201),
            ("POST", "/vendor/procurement/purchase-orders/{id}/invoice-requests/cancel", "account", "Withdraw a pending invoice instruction before a three-way match.", {"version":I,"request_id":UUID}, 200),
            ("GET", "/vendor/procurement/purchase-orders", "account", "Read purchase schedules, price locks, receipts and match status.", None, 200),
            ("POST", "/vendor/procurement/purchase-orders", "account", "Submit a direct supplier purchase request as authorized warehouse staff for separate owner approval through awards.", {"rfq_id":UUID,"line_id":UUID,"supplier_id":UUID,"expected_version":I,"offer":supply_terms(True)}, 201),
            ("POST", "/vendor/procurement/purchase-orders/{id}/dispatch", "account", "Dispatch the exact seller stock reserved for the PO or replace rejected and returned quantities. Requires current listing and verified seller authority.", {"version":I,"reference":S}, 200),
            ("POST", "/vendor/procurement/purchase-orders/{id}/receive", "account", "Record accepted and rejected quantities against a unique delivery reference.", {"version":I,"reference":S,"quantity":S,"rejected":S,"note":S}, 200),
            ("POST", "/vendor/procurement/purchase-orders/{id}/return", "account", "Record a supplier return before invoice matching.", {"version":I,"reference":S,"quantity":S,"note":S}, 200),
            ("POST", "/vendor/procurement/purchase-orders/{id}/match-invoice", "account", "Match invoice amount and quantity to order and net receipts. No funds move.", {"version":I,"reference":S,"quantity":S,"amount_minor":I}, 200),
            ("POST", "/vendor/procurement/purchase-orders/{id}/cancel", "account", "Cancel an unreceived order and release its budget and quantity.", {"version":I,"note":S}, 200),
            ("POST", "/vendor/products/{id}/recall", "account", "Block stock and sale immediately pending a product safety review.", {"version":I,"reason":S}, 200),
            ("POST", "/artisan/services", "account", "Create a versioned Artisan service draft.", SERVICE_DRAFT, 201),
            ("POST", "/memberships/{id}/qualifications", "account", "Submit two worker-owned VERIFICATION_DOCUMENT uploads using DOMAIN_RESTRICTED access for identity and trade credentials. Default admin-only files cannot be read by Provider.", {"identity_media_id":UUID,"credential_media_id":UUID,"category_key":S,"worker_name":S}, 202),
            ("POST", "/memberships/{id}/shifts", "account", "Offer verified time in one region. Ends within 24 hours of the start.", {"qualification_id":UUID,"starts_at":TIME,"ends_at":TIME,"region":S}, 201),
            ("GET", "/memberships/{id}/shifts", "account", "Read your current work shifts, appointments and attendance.", None, 200),
            ("GET", "/memberships/{id}/performance", "account", "Read one active field membership's last 720 hours of assignments, attendance, reviewed submissions and approved seconds. Worker and business owner only.", None, 200),
            ("GET", "/workspaces/{id}/shifts", "account", "Read current staff availability and assignments as the company owner.", None, 200),
            ("POST", "/artisan/shifts/{id}/withdraw", "account", "Withdraw an unassigned shift.", None, 200),
            ("GET", "/artisan/workforce/leave", "account", "List your active and upcoming private leave periods.", None, 200),
            ("POST", "/artisan/workforce/leave", "account", "Reserve personal time across employers and solo work. Withdraw conflicting offers or arrange a handover first.", {"starts_at":TIME,"ends_at":TIME}, 201),
            ("POST", "/artisan/workforce/leave/{id}/cancel", "account", "Cancel your own current or upcoming leave. Previously withdrawn shifts remain withdrawn.", None, 200),
            ("POST", "/artisan/bookings/{id}/assign-crew", "account", "After owner step-up, assign or replace the crew with the lead shift first. An empty list returns responsibility to the owner. Prior codes expire.", {"version":I,"reason":S,"shift_ids":{"type":"array","items":UUID,"maxItems":20,"uniqueItems":True}}, 200),
            ("GET", "/artisan/manpower/offers", "account", "Read current private manpower listings with headcount from one to twenty.", None, 200),
            ("POST", "/artisan/manpower/offers", "account", "Save a workforce listing as a service draft. Include headcount or crew_size. Existing review and publication rules apply.", SERVICE_DRAFT, 201),
            ("POST", "/artisan/manpower/requests/{id}/accept", "account", "Accept the workforce invitation for assessment. Only a signed buyer decision can accept a quote or commit capacity.", {"version":I}, 200),
            ("POST", "/artisan/manpower/requests/{id}/quote", "account", "Submit a labour quote for this request. Supply one verified shift per employee for a multi-person team.", MANPOWER_QUOTE, 200),
            ("GET", "/artisan/workforce/alerts", "account", "Read current qualification and shift alerts. Only the supervising Business owner sees affected assignments and the deadline.", None, 200),
            ("GET", "/artisan/workforce/availability", "account", "Find available employee shifts for an upcoming interval of up to 24 hours. Business owner only. Reservation checks remain mandatory.", None, 200),
            ("POST", "/artisan/jobs/{id}/assign-crew", "account", "After owner step-up, assign or replace the crew with the lead shift first. An empty list returns responsibility to the owner. Prior codes expire.", {"version":I,"reason":S,"shift_ids":{"type":"array","items":UUID,"maxItems":20,"uniqueItems":True}}, 200),
            ("POST", "/artisan/jobs/{id}/replace-worker", "account", "After owner step-up, replace one named assignment. Include the entire resulting roster, lead first.", {"version":I,"replaces_assignment_id":UUID,"reason":S,"shift_ids":{"type":"array","items":UUID,"minItems":1,"maxItems":20,"uniqueItems":True}}, 200),
            ("POST", "/artisan/jobs/{id}/timesheets", "account", "Report breaks and a proposed labour charge against recorded attendance. Revisions require a returned sheet.", {"assignment_id":UUID,"break_seconds":I,"work_note":S,"amount_minor":I,"currency":{"const":"NGN"}}, 201),
            ("POST", "/artisan/assignments/{id}/arrive", "account", "Record your arrival after the crew lead checks in.", {"version":I}, 200),
            ("POST", "/artisan/assignments/{id}/depart", "account", "Record your departure.", {"version":I}, 200),
            ("GET", "/artisan/timesheets/{id}/payment", "account", "Preview the issuer and worker approved charge, tax and beneficiary fee on one timesheet.", None, 200),
            ("POST", "/artisan/timesheets/{id}/payment", "account", "Worker PREPARE and company AUTHORIZE, COLLECT, CHECK or RELEASE one accepted assignment after step-up. Separate from customer collection.", {"action":{"enum":["PREPARE","AUTHORIZE","COLLECT","CHECK","RELEASE"]},"terms_digest":S,"amount_minor":I}, 200),
            ("GET", "/artisan/timesheets", "account", "Own attendance, timesheets and labour commitments, including former assignments. Supervisors see their team.", None, 200),
            ("POST", "/artisan/assignments/{id}/timesheets", "account", "Report breaks and a proposed labour charge against recorded attendance. Revisions require a returned sheet.", {"break_seconds":I,"work_note":S,"amount_minor":I,"currency":{"const":"NGN"}}, 201),
            ("POST", "/artisan/timesheets/{id}/review", "account", "After owner step-up, return the sheet or approve the exact proposed labour charge. Never transfers money.", {"decision":{"enum":["APPROVED","RETURNED"]},"reason":S,"amount_minor":I}, 200),
            ("GET", "/artisan/slots", "account", "Read the workspace worker calendar.", None, 200),
            ("GET", "/notification-status", "account", "Read your operational notice receipts and consent decisions.",None,200),
            ("POST", "/notifications/{id}/retry","account","Reconcile an exhausted request with its original notification key before expiry.",{"generation":I},200),
            ("GET", "/notifications/preferences","account","Read your channels and quiet hours from Notification.",None,200),
            ("PUT", "/notifications/preferences","account","Change configurable channels and local quiet hours. Security alerts are mandatory.",{"preferences":{"type":"array","maxItems":12,"items":{"type":"object","properties":{"category":{"enum":["ACCOUNT","ACTIVITY","TRANSACTIONAL"]},"channel":{"enum":["EMAIL","PUSH","SMS","WHATSAPP"]},"enabled":{"type":"boolean"}},"required":["category","channel","enabled"]}},"quiet_hours":{"type":"object","properties":{"start":S,"end":S,"timezone":S}},"clear_quiet_hours":{"type":"boolean"}},200),
            ("GET", "/notifications/status", "account", "Read recent service alert status. Use scope=activity for operational notices.", None, 200),
            ("GET", "/workspaces/{id}/branches", "account", "Read current company branches as owner.", None, 200),
            ("POST", "/workspaces/{id}/branches", "account", "Create a company branch with a verified owner session and region code.", {"label":S,"region":S}, 201),
            ("GET", "/workspaces/{id}/departments", "account", "Read current company departments as owner.", None, 200),
            ("POST", "/workspaces/{id}/departments", "account", "Create a company department with a verified owner session and branch parent.", {"label":S,"parent_id":UUID}, 201),
            ("GET", "/workspaces/{id}/teams", "account", "Read current company teams as owner.", None, 200),
            ("POST", "/workspaces/{id}/teams", "account", "Create a company team with a verified owner session and department parent.", {"label":S,"parent_id":UUID}, 201),
            ("PATCH", "/staff-units/{id}", "account", "Rename a branch, department or team after owner step-up.", {"label":S,"version":I}, 200),
            ("POST", "/staff-units/{id}/retire", "account", "Retire an empty unit. Reassign active employees and retire its children first.", {"version":I}, 200),
            ("GET", "/workspaces/{id}/employees", "account", "Read active memberships and current branch, department and team as owner.", None, 200),
            ("PUT", "/memberships/{id}/team", "account", "Place or move an active employee after owner step-up. Start placement_version at zero. This grants no additional permissions.", {"team_id":UUID,"membership_version":I,"placement_version":{"type":"integer","minimum":0}}, 200),
            ("GET", "/workspaces/{id}/memberships", "account", "Review invitations and staff access as the company owner.", None, 200),
            ("GET", "/employees/custody", "account", "Outstanding warehouse custody visible to the active holder or company owner.", None, 200),
            ("POST", "/employees/{id}/custody", "account", "Step-up owner assignment of a lot or opaque key tag for employee acknowledgement. Never submit an access code.", {"membership_version":I,"asset_kind":{"type":"string","enum":["WAREHOUSE_KEY","STOCK_LOT"]},"asset_id":UUID}, 201),
            ("POST", "/custody/{id}/receive", "account", "Acknowledge receipt as the active assigned warehouse employee after step-up.", None, 200),
            ("POST", "/custody/{id}/recover", "account", "Record recovery or cancellation after owner step-up before reissuing custody.", {"reason":S}, 200),
            ("GET", "/employees/handovers", "account", "Owner queue of departing members and remaining assets, warehouse approvals and bookings.", None, 200),
            ("POST", "/employees/{id}/handover", "account", "After owner step-up complete a staff exit when all outstanding responsibilities have been resolved.", {"membership_version":I,"reason":S}, 200),
            ("GET", "/workspaces/{id}/approval-rules", "account", "Read the current warehouse reviewer rules and outstanding reassignments as company owner.", None, 200),
            ("POST", "/workspaces/{id}/approval-rules", "account", "Require or retire an additional warehouse reviewer after owner step-up. Use version zero for the first rule. Owner approval is always mandatory.", {"warehouse_id":UUID,"membership_id":UUID,"expected_version":I,"action":{"type":"string","enum":["REQUIRE","RETIRE"]},"reason":S}, 201),
            ("GET", "/vendor/inventory/counterchecks", "account", "List pending counts assigned to this independent warehouse reviewer.", None, 200),
            ("POST", "/vendor/inventory/counterchecks", "account", "After step-up independently verify another worker's unchanged count under the current warehouse rule.", {"count_id":UUID,"rule_id":UUID,"reason":S}, 201),
            ("GET", "/workspaces/{id}/staff-roles", "account", "List active staff role templates for the company owner.", None, 200),
            ("POST", "/workspaces/{id}/staff-roles", "account", "Create a fixed company permission bundle after step-up. A warehouse is required for cashier and warehouse work.", {"label":S,"permissions":STAFF_PERMISSIONS,"warehouse_id":UUID}, 201),
            ("POST", "/staff-roles/{id}/retire", "account", "After step-up prevent new invitations and acceptance. Revoke active memberships separately.", None, 200),
            ("POST", "/workspaces/{id}/invitations", "account", "Choose a template or explicit permissions. Invite by verified email for 72 hours after owner step-up. Cashier and warehouse access require a warehouse. Combined reporting requires both role reports.", {"email":{"type":"string","format":"email"},"permissions":STAFF_PERMISSIONS,"warehouse_id":UUID,"template_id":UUID}, 201),
            ("GET", "/memberships", "account", "List your pending invitations and active staff memberships.", None, 200),
            ("GET", "/memberships/{id}", "account", "Read permitted operational counts for your membership and selected view.", None, 200),
            ("POST", "/invitations/{id}/accept", "account", "Accept with the verified invited email. Rechecks current role approvals.", {"version":I}, 200),
            ("POST", "/invitations/{id}/decline", "account", "Decline an unexpired invitation with the verified invited email.", {"version":I}, 200),
            ("POST", "/memberships/{id}/revoke", "account", "Revoke a company invitation or membership after owner step-up.", {"version":I,"reason":S}, 200),
            ("GET", "/artisan/trade-mappings", "account", "Navigate each legacy profile trade to a canonical category and example service form. Confers no role or credential.", None, 200),
            ("GET", "/artisan/emergency/availability", "account", "Read the owner's current emergency window and publication status.", None, 200),
            ("PUT", "/artisan/emergency/availability", "account", "Pause urgent dispatch or schedule a window of up to seven days within the approved regions. Optional centre and radius_km must be supplied together. Use tenths of a degree and a radius from 1 to 500 km. Use expected_version zero for initial setup.", {"centre":DISPATCH_AREA,"radius_km":{"type":"integer","minimum":1,"maximum":500},"service_id":UUID,"service_version":I,"expected_version":{"type":"integer","minimum":0},"state":{"enum":["AVAILABLE","PAUSED"]},"regions":{"type":"array","uniqueItems":True,"maxItems":50,"items":S},"starts_at":TIME,"ends_at":TIME}, 200),
            ("POST", "/artisan/job-requests/{id}/interest", "account", "Record interest in an open direct invitation without approving price or attendance.", {"version":I}, 200),
            ("POST", "/artisan/job-requests/{id}/accept-invitation", "account", "Acknowledge an invitation for assessment without booking work.", {"version":I}, 200),
            ("GET", "/artisan/job-requests/{id}/clarifications", "account", "Read private service scope questions, answers and invitation history.", None, 200),
            ("POST", "/artisan/job-requests/{id}/clarify", "account", "Ask a scope question or answer the other party. Use question_id for replies. Price and access require separate approval.", {"version":I,"topic":{"type":"string","enum":["SCOPE","MATERIALS","EQUIPMENT","WARRANTY","TIMING","DIMENSIONS"]},"detail":{"type":"string","minLength":3,"maxLength":500},"question_id":UUID}, 200),
            ("GET", "/artisan/job-requests", "account", "Read workspace trade requests and quotes.", None, 200),
            ("POST", "/artisan/job-requests/{id}/assess", "account", "Record findings before pricing the request.", {"version":I,"detail":S}, 200),
            ("POST", "/artisan/job-requests/{id}/decline", "account", "Decline the invitation with reasons.", {"version":I,"detail":S}, 200),
            ("POST", "/artisan/job-requests/{id}/withdraw", "account", "Withdraw a pending quote.", {"version":I,"detail":S}, 200),
            ("POST", "/artisan/job-requests/{id}/quotes", "account", "Submit a priced revision. A standard Marketplace request may include two mutually exclusive alternatives with the same expiry. Include shift_ids in lead-first order for crew work after owner step-up. Direct unstaffed estimates may instead offer up to two optional labour or consumable add-ons with an exact price and duration for each combination. Availability is rechecked on acceptance.", {**MANPOWER_QUOTE,"add_ons":JOB_ADDONS}, 200),
            ("GET", "/artisan/bookings/{id}/payment", "account", "Read the latest workspace visit payment and refund status.", None, 200),
            ("POST", "/artisan/bookings/{id}/earnings", "account", "Prepare verified earnings for an accepted direct visit after step-up.", {"version":I}, 200),
            ("POST", "/artisan/calendar/route-suggestions", "account", "Preview a same-day sequence with minimum region changes. Omit both planning-window fields to lock a stop. Accepted appointments are unchanged.", {"workspace_id":UUID,"time_zone":S,"day":{"type":"string","format":"date"},"transfer_minutes":{"type":"integer","minimum":0,"maximum":180},"visits":{"type":"array","minItems":2,"maxItems":8,"items":{"type":"object","additionalProperties":False,"required":["booking_id","version"],"dependentRequired":{"earliest_start":["latest_end"],"latest_end":["earliest_start"]},"properties":{"booking_id":UUID,"version":I,"earliest_start":TIME,"latest_end":TIME}}}},200),
            ("GET", "/artisan/calendar", "account", "Read a workspace calendar by workspace_id, from and until (RFC3339, maximum 32 days) and optional transfer_minutes. Staff may only see active assignments.", None, 200),
            ("POST", "/artisan/jobs/{id}/delay", "account", "Record a later arrival estimate for the same booking and slot. The verified lead must supply the live version and expected_revision starting at zero. No access extension.", {"version":I,"expected_revision":{"type":"integer","minimum":0},"reason":{"type":"string","enum":["TRAFFIC","PREVIOUS_JOB","WEATHER","TRANSPORT"]},"estimated_arrival":TIME}, 200),
            ("POST", "/artisan/jobs/{id}/check-out", "account", "Check out the current crew through the existing verified submit transition. Include private after-work evidence and any agreed steps, tests and cleanup.", {"version":I,"detail":S,"media_ids":UUIDS,"work":VISIT_WORK}, 200),
            ("POST", "/artisan/bookings/{id}/visit/report-arrival", "account", "Record a pending arrival. Only live code entry for the same worker and assignment can match it.", {"version":I,"observed_at":TIME}, 200),
            ("POST", "/artisan/bookings/{id}/visit/check-in", "account", "Record visit action check-in.", {"version":I,"code":S}, 200),
            ("POST", "/artisan/bookings/{id}/visit/access-denied", "account", "Record visit action access-denied.", {"version":I,"detail":S}, 200),
            ("POST", "/artisan/bookings/{id}/visit/start", "account", "Record visit action start.", {"version":I,"detail":S,"media_ids":UUIDS}, 200),
            ("POST", "/artisan/bookings/{id}/visit/pause", "account", "Record visit action pause.", {"version":I,"detail":S}, 200),
            ("POST", "/artisan/bookings/{id}/visit/resume", "account", "Record visit action resume.", {"version":I,"detail":S}, 200),
            ("POST", "/artisan/jobs/{id}/progress", "account", "Record the current lead's agreed work steps, cumulative material balance and private progress photographs.", {"version":I,"detail":S,"work":VISIT_WORK,"media_ids":UUIDS}, 200),
            ("POST", "/artisan/bookings/{id}/visit/submit", "account", "Submit after-work evidence. A quoted checklist or prior work log requires completed steps, test result and cleanup.", {"version":I,"detail":S,"media_ids":UUIDS,"work":VISIT_WORK}, 200),
            ("POST", "/artisan/claims/{id}/revisit", "account", "Record an evidenced revisit on an inspected workmanship claim.", {"version":I,"detail":S,"occurred_at":TIME,"media_id":UUID}, 200),
            ("POST", "/artisan/claims/{id}/diagnose", "account", "Record workmanship findings.", {"version":I,"detail":S}, 200),
            ("POST", "/artisan/claims/{id}/reject", "account", "Explain a workmanship claim rejection.", {"version":I,"detail":S}, 200),
            ("POST", "/artisan/claims/{id}/resolve", "account", "Propose a workmanship remedy.", {"version":I,"detail":S,"remedy":{"enum":["REPAIR","REPLACEMENT","REWORK","REVISIT"]}}, 200),
            ("POST", "/artisan/bookings/{id}/visit/propose-return", "account", "Record return visit action propose-return.", {"version":I,"detail":S,"starts_at":TIME}, 200),
            ("POST", "/artisan/bookings/{id}/visit/propose-change", "account", "Record change order action propose-change.", {"version":I,"detail":S,"addition_minor":I,"media_ids":UUIDS}, 200),
            ("POST", "/artisan/bookings/{id}/visit/withdraw-change", "account", "Record change order action withdraw-change.", {"version":I,"detail":S,"digest":S}, 200),
            ("POST", "/artisan/occurrences/{id}/reschedule", "account", "Propose a new start for a future solo occurrence. The original slot remains reserved until the customer agrees.", {"version":I,"starts_at":TIME,"detail":S}, 200),
            ("POST", "/artisan/contracts/quote", "account", "Offer invoice terms for an immutable held schedule. Requires approval by the original customer.", {"booking_id":UUID,"version":I,"booking_digest":S,"invoice_cycle":{"type":"string","enum":["PER_VISIT","WEEKLY","MONTHLY"]}}, 201),
            ("GET", "/artisan/contracts", "account", "Read scoped service agreements and occurrence, payment and alert states.", None, 200),
            ("GET", "/artisan/contracts/{id}/occurrences", "account", "Read scoped service agreements and occurrence, payment and alert states.", None, 200),
            ("GET", "/artisan/bookings", "account", "Read scoped service bookings.", None, 200),
            ("POST", "/artisan/services/{id}/slots", "account", "Make a fixed-price appointment or recurring series available. A company with multiple workers supplies shift_roster, one lead-first shift array per visit, under recent authentication.", {"version":I,"region":S,"starts_at":TIME,"time_zone":S,"shift_roster":{"type":"array","items":{"type":"array","items":UUID,"minItems":2,"maxItems":20,"uniqueItems":True}},"repeat":{"type":"object","properties":{"frequency":S,"count":I,"days":I,"checklist":S,"sla":S},"required":["frequency","count","checklist","sla"],"additionalProperties":False}}, 201),
            ("POST", "/artisan/slots/{id}/close", "account", "Withdraw an unoccupied slot.", None, 200),
            ("GET", "/artisan/services", "account", "List workspace service offerings.", None, 200),
            ("GET", "/artisan/services/{id}", "account", "Read the current service revision.", None, 200),
            ("GET", "/artisan/services/{id}/schema", "account", "Read the trade schema.", None, 200),
            ("PATCH", "/artisan/services/{id}", "account", "Replace a draft, paused or rejected service.", {**SERVICE_DRAFT,"expected_version":I}, 200),
            ("POST", "/artisan/services/{id}/submit", "account", "Submit a service revision to Admin.", {"version":I}, 200),
            ("POST", "/artisan/services/{id}/publish", "account", "Publish under the reviewed policy and active trade grant.", {"version":I}, 200),
            ("POST", "/artisan/services/{id}/pause", "account", "Suspend discovery of this service.", {"version":I}, 200),
            ("POST", "/vendor/warranties/{id}/extensions", "account", "Offer additional free protection on the same terms with recent seller step-up. Equipment must be serialized. A supplier offer needs a matched source receipt and supplier approval.", {"version":I,"scope":{"enum":["PRODUCT","EQUIPMENT","SUPPLIER"]},"days":{"type":"integer","minimum":1,"maximum":3650},"receipt_id":UUID}, 201),
            ("GET", "/vendor/procurement/purchase-orders/{id}/warranty-extensions", "account", "Read supplier extension requests and coverage for this source order after step-up.", None, 200),
            ("POST", "/vendor/warranty-extensions/{id}/respond", "account", "Approve or decline the specific receipt-backed extension as the stepped-up supplying owner.", {"terms_digest":{"type":"string","pattern":"^[0-9a-f]{64}$"},"decision":{"enum":["ACCEPT","DECLINE"]}}, 200),
            ("GET", "/vendor/goods-schedules", "account", "Read future demand for this owning workspace.", None, 200),
            ("GET", "/vendor/goods-schedules/{id}", "account", "Review proposal and timing without buyer or checkout identifiers.", None, 200),
            ("POST", "/vendor/goods-schedules/{id}/offer", "account", "Offer one product or same-category substitute for the requested quantity and unit with a goods subtotal ceiling.", {"line":{"type":"object","required":["product_id","product_version","variant_id","quantity","unit"],"additionalProperties":False,"properties":{"product_id":UUID,"product_version":I,"variant_id":UUID,"unit":S,"quantity":S}},"goods_ceiling_minor":I,"expires_at":{"type":"string","format":"date-time"}}, 201),
            ("GET", "/vendor/warranties", "account", "List product warranties serviced by this workspace, with successor access limited to covered goods and subsequent claims.", None, 200),
            ("POST", "/vendor/claims/{id}/inspect", "account", "Record diagnosis following submission or appeal.", {"version":I,"detail":S}, 200),
            ("POST", "/vendor/claims/{id}/reject", "account", "Decline an inspected claim with reasons.", {"version":I,"detail":S}, 200),
            ("POST", "/vendor/claims/{id}/visits", "account", "Offer, cancel or complete a booked repair visit with recent step-up. Completion proof never accepts the customer remedy.", {"action":{"enum":["OFFER","CANCEL","COMPLETE"]},"claim_version":I,"visit_id":UUID,"starts_at":{"type":"string","format":"date-time"},"ends_at":{"type":"string","format":"date-time"},"proof_ref":UUID}, 200),
            ("POST", "/vendor/claims/{id}/resolve", "account", "Propose a remedy for buyer acceptance.", {"version":I,"detail":S,"remedy":{"enum":["REPAIR","REPLACEMENT","REWORK","REVISIT"]}}, 200),
            ("POST", "/vendor/returns/{id}/replace", "account", "Hold another batch for ten minutes at the original warehouse. Use a distinct serial for serialized replacements. Name the original warranty only to preserve coverage through its original expiry.", {"warranty_id":UUID,"version":I,"batch":S,"serial":{"type":"string","minLength":2,"maxLength":100},"code":S}, 200),
            ("POST", "/vendor/returns/{id}/request-refund", "account", "Request independent Payment review within the inspected amount. Does not issue a refund.", {"version":I,"amount_minor":I}, 200),
            ("GET", "/vendor/returns", "account", "List returns visible to the Vendor owner by workspace, branch, order and state.", None, 200),
            ("GET", "/vendor/returns/{id}", "account", "Read a scoped return history, original terms and review ceiling.", None, 200),
            ("GET", "/vendor/returns/{id}/collection", "account", "With recent owner step-up, read the private collection reference until booked pickup ends.", None, 200),
            ("POST", "/vendor/returns/{id}/supplier-claim", "account", "With recent owner step-up, attest the inspected lot and its matched purchase receipt. Does not adjust any funds.", {"version":I,"lot_id":UUID,"receipt_id":UUID}, 201),
            ("GET", "/vendor/procurement/purchase-orders/{id}/return-claims", "account", "Read only supplier claims for your own purchase order, without consumer information.", None, 200),
            ("POST", "/vendor/supplier-claims/{id}/respond", "account", "Supplier owner answers a claim after step-up. A buyer may only record offline references for a private supplier profile.", {"outcome":{"enum":["ACCEPTED","REJECTED","OFFLINE_RECORDED"]},"evidence_ref":UUID}, 200),
            ("POST", "/vendor/returns/{id}/authorize", "account", "Authorize return and book or decline any requested vendor collection after step-up.", {"version":I,"collection_action":{"enum":["BOOK","DECLINE"]}}, 200),
            ("POST", "/vendor/returns/{id}/receive", "account", "Check batch, quantity and any serial. Booked vendor collections require recent step-up, buyer code and unique proof.", {"version":I,"collection_code":{"type":"string","pattern":"^[0-9a-f]{16}$","writeOnly":True},"collection_proof_ref":UUID,"batch":S,"serial":{"type":"string","minLength":2,"maxLength":100},"quantity":S}, 200),
            ("POST", "/vendor/returns/{id}/inspect", "account", "Record findings and disposition. Restock at most once.", {"version":I,"findings":{"type":"string","minLength":3,"maxLength":500},"disposition":{"type":"string","enum":["RESTOCK","QUARANTINE","DISPOSE"]}}, 200),
            ("GET", "/vendor/shipments", "account", "List shipments visible to the Vendor owner by workspace, branch, order and state.", None, 200),
            ("GET", "/vendor/shipments/{id}", "account", "Read the seller packing slip with warehouse and batch quantities.", None, 200),
            ("POST", "/vendor/delivery-routes", "account", "Use recent step-up to order independently booked vendor stops sharing origin, region and vehicle type.", {"shipment_ids":{"type":"array","items":UUID,"minItems":2,"maxItems":25,"uniqueItems":True}}, 201),
            ("GET", "/vendor/delivery-routes/{id}", "account", "Read the owner route and current per-shipment progress with recent step-up.", None, 200),
            ("POST", "/vendor/shipments/{id}/quote", "account", "Submit packing facts for a vendor-funded quote.", {"weight_grams":I,"length_mm":I,"width_mm":I,"height_mm":I,"vehicle":S,"handling":S,"restricted":B,"fee_minor":I}, 200),
            ("POST", "/vendor/shipments/{id}/book", "account", "Accept the exact quoted transport amount.", {"version":I,"fee_minor":I}, 200),
            ("POST", "/vendor/shipments/{id}/dispatch", "account", "Record vendor-managed dispatch.", {"version":I}, 200),
            ("GET", "/vendor/shipments/{id}/delivery-instructions", "account", "Read the buyer-authorized site instructions as the stepped-up seller owner during an active delivery booking.", None, 200),
            ("POST", "/vendor/shipments/{id}/delivered", "account", "Record vendor delivery reference pending customer inspection.", {"version":I,"proof_ref":UUID}, 200),
            ("POST", "/vendor/shipments/{id}/fail", "account", "Report failed vendor delivery.", {"version":I,"reason":S}, 200),
            ("POST", "/vendor/shipments/{id}/cancel-delivery", "account", "Cancel a quote or request cancellation from the booked carrier.", {"version":I,"reason":S}, 200),
            ("POST", "/vendor/shipments/{id}/pack", "account", "Pack the active pickup manifest.", {"version":I}, 200),
            ("POST", "/vendor/shipments/{id}/cancel", "account", "Withdraw a manifest while retaining paid inventory.", {"version":I}, 200),
            ("POST", "/vendor/shipments/{id}/record-proof", "account", "Present a fresh code during the agreed collection window. Buyer inspection is required.", {"version":I,"code":{"type":"string","pattern":"^[0-9a-f]{16}$","writeOnly":True}}, 200),
            ("GET", "/vendor/orders", "account", "Read the 100 most recent orders in an owned workspace.", None, 200),
            ("GET", "/vendor/orders/{id}", "account", "Read seller lines and pickup details.", None, 200),
            ("POST", "/vendor/orders/{id}/earnings", "account", "Attest the seller earnings identity and authorize net goods earnings for a confirmed order.", {"version": I}, 200),
            ("POST", "/vendor/orders/{id}/confirm", "account", "Confirm the unpaid seller order after current proof and stock checks.", {"version": I}, 200),
            ("GET", "/vendor/orders/{id}/notes", "account", "Read owner-only internal order notes. Optional before UUID cursor.", None, 200),
            ("POST", "/vendor/orders/{id}/notes", "account", "Record an internal fulfilment note visible only to this seller owner.", {"order_version":I,"note":S}, 201),
            ("POST", "/vendor/orders/{id}/line-cancellations", "account", "After owner step-up, decline with a reason or refer the buyer request to Payment and Admin. No stock release until the complete refund is confirmed.", {"cancellation_id":UUID,"order_version":I,"amount_minor":I,"decision":{"enum":["REFER","DECLINE"]},"reason":{"enum":["BUYER_REQUEST","FULFILMENT_REQUIRED","TERMS_EXCLUDE_CANCELLATION"]}}, 200),
            ("POST", "/vendor/orders/{id}/cancel", "account", "Decline the request and release the entire unpaid checkout.", {"version": I}, 200),
            ("GET", "/vendor/custom-orders", "account", "Read manufacturing orders as their factory owner.", None, 200),
            ("GET", "/vendor/custom-orders/{id}", "account", "Read the design, approved terms and factory history.", None, 200),
            ("POST", "/vendor/custom-orders", "account", "Start a ready-stock production request. Marketplace customers initiate custom builds.", FACTORY_ORDER, 201),
            ("POST", "/vendor/custom-orders/{id}/specifications", "account", "Propose design and sample for customer approval.", FACTORY_DESIGN, 200),
            ("POST", "/vendor/custom-orders/{id}/variations", "account", "Propose a finish or schedule change during production. Work pauses until a decision or expiry.", {"version":I,"specification_digest":S,"finish":S,"sample_reference":S,"due_at":TIME,"valid_until":TIME,"reason":S}, 200),
            ("POST", "/vendor/custom-orders/{id}/changes", "account", "Revise design. This invalidates previous approvals and quotes.", FACTORY_DESIGN, 200),
            ("POST", "/vendor/custom-orders/{id}/quote", "account", "Quote an approved design with price, deposit, expiry and lead time.", {"version":I,"design_digest":S,"terms":S,"lead_days":I,"total_minor":I,"deposit_minor":I,"currency":{"const":"NGN"},"valid_until":TIME}, 200),
            ("POST", "/vendor/custom-orders/{id}/earnings", "account", "Register the verified factory beneficiary for this accepted advance.", {"version":I}, 200),
            ("POST", "/vendor/custom-orders/{id}/dispatch", "account", "Record paid dispatch or rotate its handover code. The code expires within 24 hours.", {"version":I,"tracking_reference":S,"code":{"type":"string","pattern":"^[0-9a-f]{16}$","writeOnly":True},"valid_until":TIME}, 200),
            ("POST", "/vendor/custom-orders/{id}/return-refund", "account", "After step-up, record quarantine of the entire returned custom batch against the exact buyer filing and request independent review per installment.", {"version":I,"digest":S,"batch":S,"serial":{"type":"string","minLength":2,"maxLength":100},"quantity":S,"reason":S}, 200),
            ("POST", "/vendor/custom-orders/{id}/remedy", "account", "Propose a remedy to the customer. This does not release any funds.", FACTORY_REASON, 200),
            ("POST", "/vendor/custom-orders/{id}/cancel", "account", "Cancel before raw material consumption and release outstanding reservations.", FACTORY_REASON, 200),
            ("POST", "/vendor/production-orders", "account", "Schedule an approved build and atomically reserve its bill of materials.", {"version":I,"order_id":UUID,"warehouse_id":UUID,"batch":S,"route":{"type":"array","items":S,"minItems":1,"maxItems":100},"materials":{"type":"array","items":FACTORY_MATERIAL,"minItems":1,"maxItems":100},"starts_at":TIME,"due_at":TIME}, 200),
            ("GET", "/vendor/production-orders/{id}", "account", "Read production schedule, BOM, costs, inspection and receipt.", None, 200),
            ("POST", "/vendor/production-orders/{id}/consume", "account", "Consume reserved lots once. Include waste quantity for each lot, including zero.", {"version":I,"waste_by_lot":{"type":"object","additionalProperties":S}}, 200),
            ("POST", "/vendor/production-orders/{id}/steps", "account", "Record the next work step or final rework and itemized costs.", {"version":I,"step":I,"operator":S,"equipment":S,"labour_cost_minor":I,"equipment_cost_minor":I,"note":S}, 200),
            ("POST", "/vendor/production-orders/{id}/quality-check", "account", "Record a post-production inspection. Failed work requires rework.", {"version":I,"outcome":{"enum":["PASS","REJECT"]},"report":S}, 200),
            ("POST", "/vendor/production-orders/{id}/complete", "account", "Receive the finished lot after QC and any required buyer inspection. A single indivisible unit can carry a unique serial.", {**FACTORY_REASON,"serial":{"type":"string","minLength":2,"maxLength":100}}, 200),
            ("GET", "/vendor/pickup-windows", "account", "Read upcoming collection windows and temporary reservations.", None, 200),
            ("POST", "/vendor/pickup-windows", "account", "Offer public collection at a warehouse during a nonoverlapping window.", {"warehouse_id": UUID, "public_point": S, "starts_at": TIME, "ends_at": TIME, "capacity": I}, 201),
            ("POST", "/vendor/pickup-windows/{id}/close", "account", "Close a collection window without active reservations.", {}, 200),
            ("POST", "/vendor/pos/registers/{id}/supervisors", "account", "After owner step-up, grant or withdraw variance review for one store cashier at this register.", {"membership_id":UUID,"enabled":B}, 200),
            ("POST", "/vendor/pos/approve-cart", "account", "The owner approves the exact discount and included tax breakdown for ten minutes. Submit the same body to record the sale.", dict(POS_CART,mode={"enum":["CASH","OFFLINE_CASH"]}), 201),
            ("GET", "/vendor/pos/registers", "account", "List accessible registers and open shifts.", None, 200),
            ("POST", "/vendor/pos/registers", "account", "Create a register after owner step-up.", {"warehouse_id":UUID,"label":S}, 201),
            ("GET", "/vendor/pos/registers/{id}/stock", "account", "Find batches and local tier prices by either exact SKU or GTIN. Revalidate at sale.", None, 200),
            ("POST", "/vendor/pos/shifts", "account", "Open one register per cashier and device.", {"register_id":UUID,"device_id":UUID,"opening_minor":I}, 201),
            ("POST", "/vendor/pos/electronic", "account", "Reserve a priced basket for one online buyer. This creates no receipt or debit.", {"buyer_ref":UUID,"cart":{"type":"object","properties":dict({k:v for k,v in POS_CART.items() if k not in ("discount_minor","included_tax_minor","tax_basis")},mode={"const":"ELECTRONIC"}),"required":["device_id","shift_id","local_id","occurred_at","amount_minor","currency","lines","mode"],"additionalProperties":False}},201),
            ("GET", "/vendor/pos/electronic/{id}", "account", "Read a cashier or owner scoped payment request and its receipt number.",None,200),
            ("POST", "/vendor/pos/electronic/{id}/earnings", "account", "After owner step-up bind the exact register sale to a verified earnings account.",{"agreement_digest":S},200),
            ("POST", "/vendor/pos/sales", "account", "Record an external cash sale and deduct stock. No platform funds move.", dict(POS_CART,mode={"const":"CASH"}), 201),
            ("POST", "/vendor/pos/sync", "account", "Reconcile a device receipt once. Price or stock conflicts wait for supervisor review.", dict(POS_CART,mode={"const":"OFFLINE_CASH"}), 201),
            ("GET", "/vendor/pos/receipts/{id}", "account", "Read a scoped receipt including any adjustment.", None, 200),
            ("GET", "/vendor/pos/shifts/{id}/receipts", "account", "Export a page of shift receipts including pending conflicts.", None, 200),
            ("POST", "/vendor/pos/shifts/{id}/close", "account", "Submit the physical count after reconciling all conflicts.", {"counted_minor":I}, 200),
            ("POST", "/vendor/pos/shifts/{id}/approve-variance", "account", "The owner or a designated supervisor confirms the count after step-up. The counter cannot approve.", {"counted_minor":I,"reason":S}, 200),
            ("POST", "/vendor/pos/sales/{id}/void", "account", "After step-up, record an owner-approved void for an open shift. Voids and returns restore inspected stock. Dismissal resolves an offline conflict.", {"amount_minor":I,"reason":S}, 200),
            ("POST", "/vendor/pos/sales/{id}/return", "account", "After step-up, record a full return in the current shift of the original register within the sale terms. Voids and returns restore inspected stock. Dismissal resolves an offline conflict.", {"amount_minor":I,"reason":S}, 200),
            ("POST", "/vendor/pos/sales/{id}/dismiss", "account", "After step-up, record an owner-approved dismiss for an open shift. Voids and returns restore inspected stock. Dismissal resolves an offline conflict.", {"amount_minor":I,"reason":S}, 200),
            ("GET", "/vendor/warehouses", "account", "List warehouses in an owned workspace.", None, 200),
            ("POST", "/vendor/warehouses", "account", "Create a Vendor warehouse.", {"workspace_id": UUID, "name": S, "region": S, "address": S}, 201),
            ("PATCH", "/vendor/warehouses/{id}", "account", "With recent step-up configure hours, service regions and maximum active bin count.", {"version":I,"kind":{"type":"string","enum":["BRANCH","WAREHOUSE","SHOWROOM","FACTORY","DISTRIBUTION_CENTRE","PICKUP_POINT"]},"opening_hours":S,"coverage":{"type":"array","items":S,"minItems":1,"maxItems":100,"uniqueItems":True},"bin_capacity":{"type":"integer","minimum":1,"maximum":10000}}, 200),
            ("POST", "/vendor/warehouses/{id}/close", "account", "Close a vacant location after stock, assignments and commitments have been handed over. Requires step-up.", {"version":I,"reason":S}, 200),
            ("GET", "/vendor/warehouses/{id}/bins", "account", "List storage bins and the number of occupied lots, including retired bins for audit.", None, 200),
            ("POST", "/vendor/warehouses/{id}/bins", "account", "Create a labelled bin within the configured layout.", {"label":S}, 201),
            ("POST", "/vendor/warehouses/{id}/bins/retire", "account", "Retire only an empty bin in this location.", {"bin_id":UUID}, 200),
            ("POST", "/vendor/warehouses/{id}/putaway", "account", "Move a whole lot to an active bin in the same warehouse using the current lot version.", {"bin_id":UUID,"lot_id":UUID,"version":I}, 200),
            ("GET", "/vendor/inventory", "account", "List lots with exact quantities, current holds and available stock.", None, 200),
            ("POST", "/workspaces/{id}/inventory-valuations", "account", "After owner step-up, capture current stock by original lot cost, currency and UTC period. Uncosted and external lots count separately.", None, 201),
            ("GET", "/workspaces/{id}/inventory-valuations", "account", "Read your immutable inventory valuation history, newest first.", None, 200),
            ("GET", "/vendor/inventory/valuations/{id}/lines", "account", "Read frozen lot values and held quantities as the workspace owner.", None, 200),
            ("GET", "/vendor/inventory/alerts", "account", "Read current low-stock recommendations and expired lots. No purchase occurs automatically.", None, 200),
            ("GET", "/vendor/inventory/replenishment", "account", "Read up to 500 advisory warehouse SKU rules, low stock first. Excludes customer stock and live reservations.", None, 200),
            ("POST", "/vendor/inventory/replenishment", "account", "Set an advisory reorder threshold and target. Version zero creates a rule. Zero for both quantities disables the rule. No purchase is made.", {"warehouse_id": UUID, "sku_id": UUID, "unit": S, "threshold": S, "target": S, "expected_version": I}, 200),
            ("GET", "/vendor/inventory/{id}/reconciliation", "account", "Owner compares lot balances against receipts, transfers and reservation movements. Read only.", None, 200),
            ("POST", "/vendor/inventory/receive", "account", "Receive a batch in the SKU's unit of sale. Quantity is a decimal string.", {"warehouse_id": UUID, "sku_id": UUID, "qty": S, "unit": S, "batch": S, "owner_ref": {"type": "string", "enum": ["VENDOR", "CUSTOMER","CONSIGNMENT","PROJECT"]}, "expires_at": TIME,"custody_ref":UUID,"serial":S,"unit_cost_minor":I,"cost_currency":S}, 201),
            ("POST", "/vendor/receipts", "account", "Receive a batch in the SKU's unit of sale. Quantity is a decimal string.", {"warehouse_id": UUID, "sku_id": UUID, "qty": S, "unit": S, "batch": S, "owner_ref": {"type": "string", "enum": ["VENDOR", "CUSTOMER","CONSIGNMENT","PROJECT"]}, "expires_at": TIME,"custody_ref":UUID,"serial":S,"unit_cost_minor":I,"cost_currency":S}, 201),
            ("POST", "/vendor/pickups/{id}/handover", "account", "Present a fresh code during the agreed collection window. Buyer inspection is required.", {"version":I,"code":{"type":"string","pattern":"^[0-9a-f]{16}$","writeOnly":True}}, 200),
            ("GET", "/vendor/receipts/{id}", "account", "Read the original inbound quantity and actor using the receipt movement identifier.", None, 200),
            ("GET", "/vendor/warehouses/{id}/operations", "account", "Read location capacity, stock by owner and unit, live transfers, ready pickups and handling times over 720 hours.", None, 200),
            ("GET", "/vendor/inventory/counting-lots", "account", "Branch-scoped warehouse employee counts without reference balances or cost.", None, 200),
            ("GET", "/vendor/inventory/counts", "account", "Read the owner's count discrepancy and decision queue.", None, 200),
            ("POST", "/vendor/inventory/counts", "account", "Record an observed physical quantity and the unchanged lot version.", {"lot_id":UUID,"version":I,"qty":S,"unit":S,"reason":S}, 201),
            ("POST", "/vendor/inventory/adjust", "account", "Owner reviews a count with step-up. Approval cannot consume held stock.", {"count_id":UUID,"decision":{"enum":["APPROVE","DECLINE"]},"reason":S}, 200),
            ("GET", "/vendor/inventory/conditions", "account", "Read the owner's restricted stock history including independent lot and inspection revisions.", None, 200),
            ("POST", "/vendor/inventory/conditions", "account", "Block damaged or quarantined stock from all allocations without lowering the physical count.", {"lot_id":UUID,"version":I,"qty":S,"unit":S,"condition":S,"reason":S}, 201),
            ("POST", "/vendor/inventory/conditions/{id}/clear", "account", "Record owner inspection and clear a condition hold with a recent verified session.", {"version":I,"findings":S}, 200),
            ("POST", "/vendor/inventory/reserve", "account", "Hold available vendor-owned stock until expiry.", {"lot_id": UUID, "qty": S, "unit": S, "expires_at": TIME}, 201),
            ("POST", "/vendor/reservations/{id}/release", "account", "Release a held stock reservation once.", None, 200),
            ("POST", "/vendor/product-imports", "account", "Preview private drafts with one-based row errors. Valid for one hour.", {"workspace_id": UUID, "rows": {"type": "array", "minItems": 1, "maxItems": 100, "items": {"type": "object", "properties": PRODUCT_DRAFT}}}, 201),
            ("POST", "/vendor/product-imports/{id}/commit", "account", "Recheck and atomically save all rows as private drafts.", None, 200),
            ("POST", "/workspaces/{id}/service-uploads", "account", "Request a restricted service document upload.", {"filename":S,"mime_type":S,"size_bytes":I,"checksum_sha256":S,"purpose":{"type":"string","enum":["SERVICE_QUALIFICATION","SERVICE_INSURANCE","SERVICE_SAFETY","SERVICE_PROFILE_IMAGE","SERVICE_BEFORE","SERVICE_DURING","SERVICE_AFTER","SERVICE_CHANGE"]},"booking_id":UUID}, 201),
            ("POST", "/workspaces/{id}/service-uploads/{media_id}/complete", "account", "Complete upload for scanning.", None, 200),
            ("GET", "/workspaces/{id}/service-uploads/{media_id}", "account", "Get workspace service document scan status.", None, 200),
            ("POST", "/workspaces/{id}/product-uploads", "account", "Request a restricted product file upload.", {"filename":S,"mime_type":S,"size_bytes":I,"checksum_sha256":S,"purpose":{"type":"string","enum":["IMAGE","PROFILE_IMAGE","CERTIFICATION","SAFETY"]}}, 201),
            ("POST", "/workspaces/{id}/product-uploads/{media_id}/complete", "account", "Complete upload for scanning.", None, 200),
            ("GET", "/workspaces/{id}/product-uploads/{media_id}", "account", "Get workspace product file scan status.", None, 200),
            ("POST", "/vendor/products", "account", "Save a private Vendor product draft and reserve workspace SKUs.", PRODUCT_DRAFT, 201),
            ("GET", "/vendor/products/{id}/links", "account", "Read the current link revision for this product including stale target references.", None, 200),
            ("PUT", "/vendor/products/{id}/links", "account", "Replace optional links to published items from this workspace. Send revision zero for the first set and an empty array to clear.", {"product_version":I,"revision":{"type":"integer","minimum":0},"links":{"type":"array","maxItems":12,"items":{"type":"object","additionalProperties":False,"required":["id","kind","version"],"properties":{"id":UUID,"version":I,"kind":{"type":"string","enum":["ACCESSORY","COMPATIBLE","ALTERNATIVE","INSTALLATION"]}}}}}, 200),
            ("GET", "/vendor/products/{id}/schema", "account", "Read the attribute schema stored with this workspace's current product revision.", None, 200),
            ("POST", "/vendor/products/{id}/variants", "account", "Append variants without IDs to an editable product. Validate the entire new revision, preserving previous SKU assignments.", {"expected_version":I,"variants":PRODUCT_DRAFT["variants"]}, 200),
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
            ("POST", "/roles/{id}/withdraw", "account", "Request role withdrawal under Admin review after step-up.", {"version": I, "detail":S}, 202),
            ("GET", "/workspaces/{id}/roles", "account", "List requested role categories and their last recorded eligibility reviews. Commercial access requires an effective publication policy.", None, 200),
            ("POST", "/verification-cases/{id}/eligibility-review", "account", "Request or refresh Admin review after legal and category proof verification. The case ID identifies the category evidence.", None, 200),
            ("GET", "/workspaces/{id}", "account", "Read legal details for a workspace owned by the authenticated account.", None, 200),
            ("PATCH", "/workspaces/{id}", "account", "Save versioned legal details before opening a verification case. A registration number is claimed only after Verification confirms the business.", {"expected_version": I, "legal_name": S, "registration_country": S, "registration_registry": S, "registration_number": S, "business_form": {"type":"string","enum":["COMPANY","SOLE_PROPRIETORSHIP","PARTNERSHIP","OTHER"]}}, 200),
            ("POST", "/workspaces/{id}/select", "account", "Select a workspace the signed-in account belongs to. Selection does not grant role permissions.", None, 200),
            ("PUT", "/onboarding/{id}/role-details/{role}", "account", "Save role-specific draft details using the current application version. Categories must belong to the requested role.", {"expected_version": I, "details": {"type": "object", "additionalProperties": False, "properties": {"categories": {"type": "array", "items": S}, "merchant_models": {"type": "array", "items": S}, "regions": {"type": "array", "items": S}, "skills": {"type": "array", "items": S}, "crew_capacity": I, "listing_modes":{"type":"array","uniqueItems":True,"items":S},"availability":{"type":"array","uniqueItems":True,"items":{"enum":["WEEKDAYS","WEEKENDS","EVENINGS","ON_CALL","BY_APPOINTMENT"]}}}}}, 200),
            ("POST", "/workspaces/{id}/verification-uploads", "account", "Request a signed upload for a private legal document or a document bound to a submitted role and category.", {"filename": S, "mime_type": S, "size_bytes": I, "checksum_sha256": S, "purpose": {"type": "string", "enum": ["CATEGORY_ELIGIBILITY"]}, "role": {"type": "string", "enum": ["VENDOR", "ARTISAN"]}, "category_key": S}, 201),
            ("GET", "/workspaces/{id}/verification-uploads/{media_id}", "account", "Read the scan status for a verification document owned by this legal subject.", None, 200),
            ("POST", "/workspaces/{id}/verification-uploads/{media_id}/complete", "account", "Complete the upload and send the document to Media for scanning.", None, 200),
            ("GET", "/workspaces/{id}/verification-cases", "account", "List legal verification cases, or list category case references for the requested role. Read an individual category case for its current outcome.", None, 200),
            ("POST", "/workspaces/{id}/verification-cases", "account", "Open a legal or category verification draft. For an itemized legal or category case supply one evidence_types entry per media ID in the same order. See onboarding options for required and optional documents. Omit for a combined dossier. Category cases require a submitted application for that exact role and category. Documents must belong to the workspace legal subject.", {"requirement_key": {"type": "string", "enum": ["IDENTITY", "BUSINESS_REGISTRATION", "CATEGORY_ELIGIBILITY"]}, "role": {"type": "string", "enum": ["VENDOR", "ARTISAN"]}, "category_key": S, "evidence_types": WORKSPACE_EVIDENCE_TYPES, "media_ids": {"type": "array", "minItems": 1, "maxItems": 10, "uniqueItems": True, "items": UUID}}, 201),
            ("GET", "/verification-cases/{id}", "account", "Read one workspace verification case and its current authoritative outcome.", None, 200),
            ("POST", "/verification-cases/{id}/reapply", "account", "After step-up, replace expired or rejected evidence with a fresh draft. Existing decisions remain historical.", {"verification_id":UUID,"media_ids":UUIDS,"reason":S,"evidence_types":WORKSPACE_EVIDENCE_TYPES}, 201),
            ("POST", "/verification-cases/{id}/renew", "account", "Renew expired evidence after step-up. A fresh draft requires independent verification and preserves the prior decision.", {"verification_id":UUID,"media_ids":UUIDS,"reason":S,"evidence_types":WORKSPACE_EVIDENCE_TYPES}, 201),
            ("POST", "/verification-cases/{id}/registration-correction", "account", "Request a supervised correction for a conflicting registration before category verification. Repeat the same proposal with a new command key to read the decision. Clearance creates an unverified draft only.", {"verification_id":UUID,"expected_version":I,"registration_number":S,"media_ids":UUIDS,"evidence_types":LEGAL_EVIDENCE_TYPES}, 200),
            ("POST", "/verification-cases/{id}/representatives", "account", "Replace both representative and signing authority records with a complete private business dossier after step-up. Dependent approvals expire until reverified.", {"verification_id":UUID,"media_ids":UUIDS,"reason":S,"evidence_types":LEGAL_EVIDENCE_TYPES}, 201),
            ("POST", "/verification-cases/{id}/appeal", "account", "Use recent step-up to challenge the exact rejected proof or category decision. Admin review never grants a role.", {"verification_id":UUID,"grounds":S}, 202),
            ("GET", "/verification-cases/{id}/appeal", "account", "Read the owner-only pending or decided challenge without the private grounds.", None, 200),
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
            ("POST", "/vendor/managed-supply/{id}/claim", "actor", "Review the exact claim history digest after recent step-up. Authorize or decline first. Record a received return or repaired or replaced warranty item for source confirmation. Only an acknowledged return on protected funds can queue an independent financial review.", {"version":I,"digest":S,"action":{"enum":["AUTHORIZE","DECLINE","RECEIVED","REPAIRED","REPLACED"]},"reason":S,"reference":S}, 200),
            ("POST", "/vendor/managed-supply/{id}/invoice", "actor", "Issue an invoice for fully accepted deliveries. Verify current seller earnings authority and Payment fees and taxes.", {"version":I}, 201),
            ("POST", "/vendor/managed-supply/{id}/dispatch", "actor", "Dispatch reserved goods on approved purchase order terms. Record a traceable delivery reference and full or partial quantity.", {"version":I,"reference":S,"quantity":S}, 200),
            ("GET", "/vendor/managed-supply", "actor", "Read managed requests for the workspace owner, including claim history and the latest verified refund amount. Occupant and manager identities remain private.", None, 200),
            ("GET", "/work-requests/{id}/payment", "actor", "Read the assigned provider's Business maintenance collection, settlement and verified refund amounts, including pending status and observation time.", None, 200),
            ("GET", "/artisan/assets/{id}/service-history","account","Read technical history and original warranty from the authority for this assigned work request.",None,200),
            ("POST", "/artisan/jobs/{id}/asset-record","account","Submit the completion report to Owner or Business using the assigned work request and current source job version.",{"asset_id":UUID,"version":I,"fault":S,"service":S,"checklist":S,"part":S,"part_serial":S,"batch":S,"recommendation":S,"estimated_minor":I,"next_due":TIME},200),
            ("GET", "/artisan/service-warranties","account","Read supplemental coverage, claim evidence, response deadlines and recurrence.",None,200),
            ("POST", "/artisan/jobs/{id}/service-warranties","account","Offer additional workmanship or traceable installed part coverage for buyer approval after job acceptance.",{"scope":{"enum":["PART","WORKMANSHIP"]},"part":S,"serial":S,"batch":S,"terms":S,"exclusions":S,"transferable":{"type":"boolean"},"days":I,"response_hours":I},200),
            ("POST", "/artisan/service-warranties/{id}/extend","account","Offer a longer term on an active warranty without reducing coverage.",{"version":I,"ends_at":TIME},200),
            ("GET", "/artisan/warranties","account","List booking workmanship coverage, diagnosis, decision and appeal history.",None,200),
            ("GET", "/owner-work-requests/{id}/payment", "actor", "Read payment facts linked to the signed-in artisan's assigned Owner job. Returns distinct settlement, offline acknowledgment and pending or confirmed refund fields.", None, 200),
            ("POST", "/owner-work-requests/{id}/quotes", "actor", "Quote on an open owner request (one per artisan); delivered to the owner as artisan.quote.submitted.v1.", {"provider_display_name": S, "scope": S, "amount_minor": I, "currency": S, "earliest_start_at": TIME, "valid_until": TIME, "warranty_days": I, "evidence_media_ids": UUIDS}, 201),
            ("POST", "/owner-work-requests/{id}/job-events", "actor", "Record a job event on an owner job assigned to this artisan; delivered as artisan.job.event_recorded.v1 with a unique event_id.", {"event_type": S, "note": S, "evidence_media_ids": UUIDS, "amount_minor": I, "occurred_at": TIME, "external_job_ref": S}, 201),
        ],
        "internal": [
            ("GET", "/vendor-artisan/commands/{id}", "Signed Admin only. Read the immutable receipt for an approved event replay command."),
            ("GET", "/vendor-artisan/worker-observations", "Signed Admin read of completed worker attempts, failures, consecutive failures and last duration."),
            ("GET", "/vendor-artisan/reconciliation/{id}", "Signed Admin only. One event delivery observation without payload, private references or errors."),
            ("POST", "/vendor-artisan/reconciliation/{id}/replay", "Signed Admin only. Requeue a single dead event after independent approval of its exact failure. No payload edits."),
            ("GET", "/vendor-artisan/customer-rfqs", "Marketplace only. List requests for the delegated buyer."),
            ("POST", "/vendor-artisan/customer-rfqs", "Signed Marketplace buyer only. Invite the active sellers behind public RFQ listings."),
            ("GET", "/vendor-artisan/customer-rfqs/{id}", "Signed Marketplace buyer only. Read the bound request and competing current quotes."),
            ("POST", "/vendor-artisan/customer-rfqs/{id}/cancel", "Signed Marketplace buyer only. Cancel the unchanged open request."),
            ("POST", "/vendor-artisan/procurement/requests", "Signed Business or Owner only. Publish an approved request against current property authority and spending ceiling."),
            ("GET", "/vendor-artisan/procurement/requests/{id}", "Signed Business or Owner only. Match the organisation_id or owner_account_id and exact tender before returning current offers."),
            ("POST", "/vendor-artisan/procurement/awards", "Signed Business or Owner only. Revalidate the exact approved bid and atomically reserve stock for the matching property order."),
            ("GET", "/vendor-artisan/managed-supply/wholesale", "Signed Business only. Read current public wholesale price books for approved goods, with quantity thresholds and no private tiers."),
            ("GET", "/vendor-artisan/managed-supply/products", "Signed PM, Owner or Business. Published goods for a managed property."),
            ("GET", "/vendor-artisan/managed-supply/services", "Signed PM, Owner or Business. Published Artisan services."),
            ("GET", "/vendor-artisan/managed-supply/equipment", "Signed PM, Owner or Business. Eligible equipment for rental requests."),
            ("GET", "/vendor-artisan/managed-supply/vendors", "Signed PM, Owner or Business. Vendor directory with public product references."),
            ("POST", "/vendor-artisan/managed-supply", "Signed PM, Owner or Business. Fetch the exact source-approved command and reserve goods or equipment, request a service, or cancel a reservation."),
            ("GET", "/vendor-artisan/managed-supply/{id}/status", "Signed matching source only. Exact delivery, quote and booking terms."),
            ("POST", "/vendor-artisan/managed-supply/{id}/decision", "Signed matching source only. Apply cancellation, receipt, dispute or a rental confirmation or return. CONFIRM_RENTAL requires the exact funded allocation. RETURN_RENTAL requires the approved invoice digest, usage and reason."),
            ("POST", "/vendor-artisan/managed-supply/{id}/accept", "Signed matching source only. Book the approved exact service quote after live eligibility checks."),
            ("GET", "/vendor-artisan/managed-supply/{id}/visit", "Signed Owner or Business with current actor, matching source and organisation. Read current appointment and inspection counts. ID identifies the booking."),
            ("GET", "/vendor-artisan/managed-supply/{id}/manager-feedback", "Signed manager actor subject to original order and source authority. Read current report and own feedback receipts. ID identifies the command."),
            ("POST", "/vendor-artisan/managed-supply/{id}/manager-feedback", "Signed manager actor subject to original order and source authority. Submit feedback on a service booking. ID identifies the command."),
            ("GET", "/vendor-artisan/managed-supply/{id}/visit/feedback", "Signed Owner or Business actor with current source approval and matching organisation. Read actor-scoped review, response, complaint, case, appeal and enforcement receipts for the booking."),
            ("POST", "/vendor-artisan/managed-supply/{id}/visit/feedback", "Signed Owner or Business actor with current source approval and matching organisation. Submit REVIEW, COMPLAINT or APPEAL against the exact booking, report and source digest."),
            ("POST", "/vendor-artisan/managed-supply/{id}/visit/evidence", "Signed Owner or Business with current actor, matching source and organisation. Read one scanned photo for the current report by digest, phase and index. ID identifies the booking."),
            ("POST", "/vendor-artisan/managed-supply/{id}/visit/authorize", "Signed Owner or Business with current actor, matching source and organisation. Apply authorize at the exact visit version with an optional entry_directions and contact_role pair for the current lead. ID identifies the booking."),
            ("POST", "/vendor-artisan/managed-supply/{id}/visit/revoke", "Signed Owner or Business with current actor, matching source and organisation. Apply revoke at the exact visit version. ID identifies the booking."),
            ("POST", "/vendor-artisan/managed-supply/{id}/visit/no-show", "Signed Owner or Business with current actor, matching source and organisation. Apply no-show at the exact visit version. ID identifies the booking."),
            ("POST", "/vendor-artisan/managed-supply/{id}/visit/accept", "Signed Owner or Business with current actor, matching source and organisation. Apply accept at the exact visit version. ID identifies the booking."),
            ("POST", "/vendor-artisan/managed-supply/{id}/visit/rework", "Signed Owner or Business with current actor, matching source and organisation. Apply rework at the exact visit version. ID identifies the booking."),
            ("GET", "/vendor-artisan/managed-supply/{id}", "Signed PM only. Current supplier status by the original actor's command ID."),
            ("GET", "/artisans/search", "Directory search of verified, listed, available artisans (query: trade, region, skill, availability, limit) with completed and rework job counts; no contact details (property-manager-service, individual-owner-service, business-operations-service)."),
            ("POST", "/vendor-artisan/communications/contexts", "Request access to an existing commercial context."),
            ("GET", "/vendor-artisan/communications/contexts", "List currently authorized communication contexts. Use next_before for the next page."),
            ("POST", "/vendor-artisan/communications/contexts/{id}/consent", "Set or revoke your own voice, video and direct exchange preferences for one grant pair."),
            ("GET", "/vendor-artisan/communications/contexts/{id}", "Read the current participant grant and verified CF Meet reference."),
            ("POST", "/vendor-artisan/communications/contexts/{id}/participants/revoke", "Revoke your own communication grant and queue external removal."),
            ("GET", "/vendor-artisan/taxonomy/requests", "Admin reads open catalogue requests without requester identities."),
            ("POST", "/vendor-artisan/taxonomy/validate", "Admin validates a draft against the imported schema and latest revision."),
            ("POST", "/vendor-artisan/taxonomy/commands", "Admin applies a signed, dual-approved publication rule or retirement."),
            ("GET", "/vendor-artisan/taxonomy/{id}/effective-policy", "Admin or Marketplace reads the effective publication rule including retirement."),
            ("GET", "/vendor-artisan/commerce/commitments/{id}/pickup", "Marketplace reads collection options and selections for a held quote."),
            ("POST", "/vendor-artisan/commerce/commitments/pickup", "Marketplace reserves collection capacity at every origin for a delegated buyer."),
            ("GET", "/vendor-artisan/commerce/order-preferences/{id}", "Signed Marketplace buyer reads a preference for a specific order and checkout."),
            ("POST", "/vendor-artisan/commerce/order-preferences/{id}", "Record a signed Marketplace buyer decision on an order. Only explicitly linked paid orders can share an alias."),
            ("GET", "/vendor-artisan/commerce/commitments/{id}/orders", "Read an authenticated buyer order group."),
            ("POST", "/vendor-artisan/commerce/commitments/authorize", "Bind held stock and approved seller earnings before a buyer collection."),
            ("POST", "/vendor-artisan/commerce/replacements", "Confirm the batch and serial of a replacement as the signed buyer."),
            ("POST", "/vendor-artisan/commerce/order-disputes", "Marketplace delegated customer. Open, appeal or acknowledge a dispute for one exact paid order line."),
            ("POST", "/vendor-artisan/commerce/line-cancellations", "Hold one unpicked order line for cancellation review as the original signed buyer."),
            ("POST", "/vendor-artisan/commerce/warranty-extensions", "Record the signed buyer decision on an exact free warranty extension."),
            ("POST", "/vendor-artisan/commerce/warranty-handover", "Authorize a pre-agreed servicing proposal as the signed Marketplace buyer."),
            ("POST", "/vendor-artisan/commerce/goods-schedules", "Create a schedule for the authenticated Marketplace purchaser."),
            ("GET", "/vendor-artisan/commerce/goods-schedules/{id}", "Read an exact buyer-scoped schedule and released checkout records."),
            ("POST", "/vendor-artisan/commerce/goods-schedules/actions", "Record approval, cancellation or opening a single checkout for a scheduled occurrence."),
            ("POST", "/vendor-artisan/commerce/warranty-invitations", "Record a signed invitation for transferable purchased coverage."),
            ("GET", "/vendor-artisan/commerce/product-warranties/{id}", "Read coverage and holder-scoped claims with signed Marketplace identity."),
            ("POST", "/vendor-artisan/commerce/warranty-transfers", "Accept, decline or revoke one live transfer."),
            ("POST", "/vendor-artisan/commerce/warranty-visits", "Book, decline or cancel an exact appointment as the current holder."),
            ("POST", "/vendor-artisan/commerce/claims", "Submit or respond to a warranty claim as the signed buyer."),
            ("POST", "/vendor-artisan/commerce/returns", "Request a return for the signed buyer, original batch and serial when present."),
            ("POST", "/vendor-artisan/commerce/commitments/delivery", "Request seller-funded transport to a buyer-approved destination."),
            ("POST", "/vendor-artisan/commerce/commitments/delegate", "Signed Marketplace buyer. Create or revoke an exact shipment permit."),
            ("POST", "/vendor-artisan/commerce/commitments/delegate-inspection", "Signed Marketplace delegate only. Use a permit once for inspection and handover."),
            ("POST", "/vendor-artisan/commerce/commitments/inspection", "Verify a signed buyer inspection and post accepted quantities to the stock ledger."),
            ("POST", "/vendor-artisan/commerce/commitments/orders", "Request seller confirmation for accepted collection terms."),
            ("POST", "/vendor-artisan/commerce/commitments/hold", "Marketplace reserves all lots for a delegated buyer until the quote expires."),
            ("POST", "/vendor-artisan/commerce/commitments/cancel", "Marketplace closes the quote and atomically releases all held lots."),
            ("GET", "/vendor-artisan/commerce/commitments/{id}", "Marketplace reads a delegated buyer commitment by quote ID."),
            ("GET", "/vendor-artisan/custom-orders", "Marketplace delegated customer. Read buyer manufacturing orders."),
            ("GET", "/vendor-artisan/custom-orders/{id}", "Marketplace delegated customer. Read your order and the latest approval digest."),
            ("POST", "/vendor-artisan/custom-orders", "Marketplace delegated customer. Request a custom build for a published made-to-order SKU."),
            ("POST", "/vendor-artisan/custom-orders/{id}/decide-variation", "Marketplace delegated customer. Decide the exact proposed finish or schedule variation."),
            ("POST", "/vendor-artisan/custom-orders/{id}/approve-design", "Marketplace delegated customer. Approve exact measurements, design and sample."),
            ("POST", "/vendor-artisan/custom-orders/{id}/accept", "Marketplace delegated customer. Accept the current quote."),
            ("POST", "/vendor-artisan/custom-orders/{id}/inspect", "Marketplace delegated customer. Accept the inspected goods before the factory records output."),
            ("POST", "/vendor-artisan/custom-orders/{id}/defects", "Marketplace delegated customer. Report a defect for rework."),
            ("POST", "/vendor-artisan/custom-orders/{id}/authorize-deposit", "Freeze the accepted terms and advance before payment collection."),
            ("POST", "/vendor-artisan/custom-orders/{id}/authorize-balance", "Freeze the accepted terms and balance before payment collection."),
            ("POST", "/vendor-artisan/custom-orders/{id}/receive", "Delegated buyer. Confirm physical delivery with a one-time seller code."),
            ("POST", "/vendor-artisan/custom-orders/{id}/installation", "Delegated buyer. Link a separately confirmed Artisan appointment for the same buyer."),
            ("POST", "/vendor-artisan/custom-orders/{id}/claim", "Delegated buyer. Open a warranty claim within the pinned warranty window."),
            ("POST", "/vendor-artisan/custom-orders/{id}/return", "Delegated buyer. Request return review under the original return window."),
            ("POST", "/vendor-artisan/custom-orders/{id}/dispute", "Delegated buyer. Dispute a proposed product remedy."),
            ("POST", "/vendor-artisan/custom-orders/{id}/resolve", "Delegated buyer. Acknowledge the completed remedy."),
            ("POST", "/vendor-artisan/custom-orders/{id}/cancel", "Marketplace delegated customer. Cancel before production."),
            ("GET", "/vendor-artisan/project-supply/contracts/{id}/progress", "Professional Services only. Read ordered line status and counts against the currently approved schedule. No supplier, customer or financial details."),
            ("POST", "/vendor-artisan/project-supply/contracts/{id}/payables", "Original Owner or Business authority only. Read candidate invoice and trade charges on this approved project schedule. Exact signed sponsor required. No financial mutation."),
            ("GET", "/vendor-artisan/project-supply/contracts/{id}/completion", "Professional Services only. Read complete usage and independent visit evidence for every approved line. Requires exact schedule digest."),
            ("POST", "/vendor-artisan/project-supply/seal", "Professional Services only. Freeze an approved schedule before an inspected variation. Refuse after the first invitation."),
            ("POST", "/vendor-artisan/project-supply/requests", "Professional Services only. Open a private material tender against the source-approved BOQ line."),
            ("POST", "/vendor-artisan/artisan/work-packages/requests", "Professional Services only. Request one scoped trade package. Whole construction cannot be assigned here."),
            ("GET", "/vendor-artisan/project-supply/{id}", "Professional Services only. Read project offers, work or project material balances."),
            ("POST", "/vendor-artisan/project-supply/evidence", "Resolve an exact submitted trade photo after live project verification. Requires the delegated Professional inspector or an active Owner or Business grant and completed trade."),
            ("POST", "/vendor-artisan/project-supply/{id}/declarations", "Professional Services only. Record the approved contractor or inspector disclosure."),
            ("POST", "/vendor-artisan/project-supply/{id}/awards", "Professional Services only. Award one exact offer and reserve the goods within the spending and quantity ceiling."),
            ("POST", "/vendor-artisan/project-supply/{id}/receipts", "Professional Services only. Record a partial site delivery with action RECEIVE."),
            ("POST", "/vendor-artisan/project-supply/{id}/match-invoice", "Professional Services only. Match the exact purchase order, invoice and complete site receipts."),
            ("POST", "/vendor-artisan/project-supply/{id}/usage", "Professional Services only. Record site CONSUME, WASTE, LOSS or RETURN against received quantities."),
            ("POST", "/vendor-artisan/project-supply/{id}/accept", "Professional Services only. Accept the priced and authorized trade scope."),
            ("POST", "/vendor-artisan/project-supply/{id}/cancel", "Professional Services only. Cancel an unaccepted trade request."),
            ("POST", "/vendor-artisan/project-supply/{id}/visit/authorize", "Professional Services only. Use the visit booking ID. The contractor controls entry. Only the independent inspector can decide the submitted trade report."),
            ("POST", "/vendor-artisan/project-supply/{id}/visit/revoke", "Professional Services only. Use the visit booking ID. The contractor controls entry. Only the independent inspector can decide the submitted trade report."),
            ("POST", "/vendor-artisan/project-supply/{id}/visit/accept", "Professional Services only. Use the visit booking ID. The contractor controls entry. Only the independent inspector can decide the submitted trade report."),
            ("POST", "/vendor-artisan/project-supply/{id}/visit/rework", "Professional Services only. Use the visit booking ID. The contractor controls entry. Only the independent inspector can decide the submitted trade report."),
            ("GET", "/vendor-artisan/combined/packages", "Marketplace buyer reads current mixed offers."),
            ("POST", "/vendor-artisan/combined/transactions/{id}/installation-review", "Refer original, unstarted package labour and its tax for independent financial review after eligibility loss."),
            ("GET", "/vendor-artisan/combined/transactions/{id}", "Read a delegated Marketplace buyer's original package obligations."),
            ("POST", "/vendor-artisan/combined/checkout", "Create a digest-bound buyer quote for a verified package and available installation slot."),
            ("POST", "/vendor-artisan/commerce/quotes", "Marketplace requests a signed product subtotal for the buyer and checkout. No reservation, tax, shipping or payment."),
            ("GET", "/vendor-artisan/services/{id}/price-preview","Preview current rates for an eligible service region without creating a booking or charge."),
            ("GET", "/vendor-artisan/services/{id}/slots", "Read future available service slots."),
            ("GET", "/vendor-artisan/job-requests", "Read the signed buyer's private requests."),
            ("POST", "/vendor-artisan/job-requests", "Invite a listed trade service to assess a job."),
            ("GET", "/vendor-artisan/job-requests/{id}/clarifications", "Read the delegated buyer's private scope history."),
            ("POST", "/vendor-artisan/job-requests/{id}/clarify", "Submit a scope question or answer as the delegated buyer."),
            ("POST", "/vendor-artisan/job-requests/{id}/accept", "Confirm one current quote option by exact digest as the requesting buyer."),
            ("POST", "/vendor-artisan/job-requests/{id}/cancel", "Cancel a request as the requesting buyer."),
            ("GET", "/vendor-artisan/pos-charges/{id}", "The signed Marketplace buyer reads a register charge."),
            ("POST", "/vendor-artisan/pos-charges/{id}", "The signed Marketplace buyer accepts an exact Payment quote for one register sale."),
            ("GET", "/vendor-artisan/bookings/{id}/payment", "Delegated Marketplace buyer reads accepted direct visit charges."),
            ("POST", "/vendor-artisan/bookings/{id}/payment", "Delegated Marketplace buyer authorizes one locked Payment quote for this visit."),
            ("POST", "/vendor-artisan/bookings/{id}/visit/authorize", "Signed buyer visit action authorize."),
            ("POST", "/vendor-artisan/bookings/{id}/visit/revoke", "Signed buyer visit action revoke."),
            ("POST", "/vendor-artisan/bookings/{id}/visit/no-show", "Signed buyer visit action no-show."),
            ("POST", "/vendor-artisan/bookings/{id}/visit/accept", "Signed buyer visit action accept."),
            ("POST", "/vendor-artisan/bookings/{id}/visit/rework", "Signed buyer visit action rework."),
            ("GET", "/vendor-artisan/service-warranties", "Read coverage and offers as the signed beneficiary or proposed recipient."),
            ("POST", "/vendor-artisan/service-warranties/{id}/actions", "Record beneficiary approval, transfer, claim or response after Marketplace checks evidence."),
            ("POST", "/vendor-artisan/bookings/{id}/claims", "Signed workmanship warranty claim or response."),
            ("POST", "/vendor-artisan/bookings/{id}/visit/accept-return", "Signed buyer return visit decision accept-return."),
            ("POST", "/vendor-artisan/bookings/{id}/visit/decline-return", "Signed buyer return visit decision decline-return."),
            ("POST", "/vendor-artisan/bookings/{id}/visit/approve-change", "Signed buyer change order decision approve-change."),
            ("POST", "/vendor-artisan/bookings/{id}/visit/raise-cap", "Signed direct customer emergency cap increase against the current paused visit."),
            ("POST", "/vendor-artisan/bookings/{id}/visit/decline-change", "Signed buyer change order decision decline-change."),
            ("POST", "/vendor-artisan/bookings/{id}/evidence", "Read one buyer-scoped visit photograph."),
            ("GET", "/vendor-artisan/contracts/{id}/quote", "Read a held quote for the original customer."),
            ("POST", "/vendor-artisan/occurrences/{id}/reschedule", "Signed Marketplace buyer confirms the changed future occurrence by digest."),
            ("POST", "/vendor-artisan/occurrences/{id}/decline-reschedule", "Signed Marketplace buyer declines the proposed change."),
            ("POST", "/vendor-artisan/occurrences/{id}/report-missed", "Signed Marketplace buyer reports a missed occurrence."),
            ("POST", "/vendor-artisan/contracts/{id}/accept", "Confirm a quoted schedule for its verified buyer."),
            ("POST", "/vendor-artisan/contracts/{id}/terminate", "Stop future service visits for the original customer."),
            ("GET", "/vendor-artisan/contracts", "Read scoped service agreements and occurrence, payment and alert states."),
            ("GET", "/vendor-artisan/contracts/{id}/occurrences", "Read scoped service agreements and occurrence, payment and alert states."),
            ("POST", "/vendor-artisan/contracts/{id}/pause", "Suspend entry for future service visits and revoke unused codes."),
            ("POST", "/vendor-artisan/contracts/{id}/resume", "Resume future visits without restoring old access codes."),
            ("POST", "/vendor-artisan/contracts/{id}/renew", "Link an independently accepted successor schedule without charging the buyer."),
            ("POST", "/vendor-artisan/restriction-notices/{id}", "Marketplace worker only. Signed bounded recipient read by original suspension event. Omit fields for the first page. Supply after or target with one account ID."),
            ("GET", "/vendor-artisan/booking-activity/{id}", "Marketplace worker only. Resolve a current direct service appointment alert from its authenticated outbox event ID."),
            ("GET", "/vendor-artisan/bookings", "Read the signed buyer's commitments."),
            ("GET", "/vendor-artisan/product-recalls/{id}/notice", "Marketplace confirmation of a product-wide safety notice bound to the exact decision event."),
            ("GET", "/vendor-artisan/products/{id}/related", "Read only currently published connections for Marketplace."),
            ("GET", "/vendor-artisan/products/{id}/reviews", "Read moderated Vendor reviews and sample counts."),
            ("GET", "/vendor-artisan/services/{id}/reviews", "Read moderated Artisan reviews and sample counts."),
            ("GET", "/vendor-artisan/risk/alerts", "Read active restrictions for the delegated buyer."),
            ("POST", "/vendor-artisan/admin/listings/{id}/document", "Resolve an assigned Admin review of the exact product revision. Validate the current assignment and document position, record a receipt and return a short-lived URL."),
            ("GET", "/vendor-artisan/admin/roles/{id}/oversight", "Admin-only status and verification references scoped to a Provider eligibility review."),
            ("POST", "/vendor-artisan/admin/decisions", "Apply an independently verified Admin decision for the exact feedback reference, case version, digest and maker/checker pair."),
            ("GET", "/vendor-artisan/resident-visits/{id}", "Read service arrivals with signed guest or tenant authority."),
            ("POST", "/vendor-artisan/resident-visits/{id}", "File a complaint, verified review or appeal for an authorized resident visit."),
            ("GET", "/vendor-artisan/complaints", "Read own incidents, eligible policy references and complaints."),
            ("POST", "/vendor-artisan/complaints", "File a complaint about a verified source relationship."),
            ("POST", "/vendor-artisan/incidents", "Report an incident with private evidence for a verified transaction."),
            ("POST", "/vendor-artisan/insurance/claims", "Request inspection, repair, replacement or indemnity under a verified policy."),
            ("GET", "/vendor-artisan/insurance/claims/{id}", "Read the private claim timeline and insurer decision."),
            ("POST", "/vendor-artisan/insurance/claims/{id}/evidence", "Add evidence before referral."),
            ("POST", "/vendor-artisan/insurance/claims/{id}/refer", "Freeze the claim for licensed insurer referral. External activation may be pending."),
            ("GET", "/vendor-artisan/insurance/claims/{id}/notice", "Read the current insurance claim event and optional buyer recipient for Marketplace."),
            ("POST", "/vendor-artisan/insurance/claims/{id}/work-response", "Confirm or dispute insurer work on behalf of the original claimant."),
            ("POST", "/vendor-artisan/insurance/claims/{id}/record-outcome", "Request decision readback. Only the insurer can determine the outcome."),
            ("GET", "/vendor-artisan/reviews", "Read the delegated buyer feedback history."),
            ("POST", "/vendor-artisan/reviews", "Submit a review for a verified completed relationship."),
            ("POST", "/vendor-artisan/reviews/{id}/challenge", "Appeal an adverse outcome."),
            ("POST", "/vendor-artisan/risk/report", "Report a risk on an authorized relationship."),
            ("GET", "/vendor-artisan/rental-catalogue", "Marketplace only. Search eligible equipment with public price and calendar filters."),
            ("GET", "/vendor-artisan/equipment", "Browse inspected rental equipment. Quote a period to check availability."),
            ("GET", "/vendor-artisan/rentals", "Read your agreements, charges and return history."),
            ("GET", "/vendor-artisan/rentals/{id}", "Read a delegated buyer rental."),
            ("POST", "/vendor-artisan/rentals/{id}/authorize", "Protect capacity before collecting against the locked Payment quote."),
            ("POST", "/vendor-artisan/rentals/quote", "Quote an available serial for a whole number of units. Link your confirmed licensed operator booking when required."),
            ("POST", "/vendor-artisan/rentals/{id}/reserve", "Hold a quoted time interval and operator until expiry."),
            ("POST", "/vendor-artisan/rentals/{id}/cancel", "Release an unpaid quote or reservation."),
            ("POST", "/vendor-artisan/rentals/{id}/confirm", "Accept terms with Payment proof of rent and segregated deposit."),
            ("POST", "/vendor-artisan/rentals/{id}/approve-extension", "Approve the exact revised term and charge before payment."),
            ("POST", "/vendor-artisan/rentals/{id}/accept-replacement", "Recheck eligibility and custody before swapping serials."),
            ("POST", "/vendor-artisan/rentals/{id}/receive", "Buyer acknowledges receipt at the agreed destination."),
            ("POST", "/vendor-artisan/rentals/{id}/request-early-return", "Request a shorter return deadline at the original agreed rent including paid extensions. Custody and deposit remain active."),
            ("POST", "/vendor-artisan/rentals/{id}/breakdown", "Report a breakdown and stop use."),
            ("POST", "/vendor-artisan/rentals/{id}/accept-damage", "Accept a specific damage proposal without moving funds."),
            ("POST", "/vendor-artisan/rentals/{id}/dispute", "Dispute the assessed charge and keep the case open."),
            ("POST", "/vendor-artisan/rentals/{id}/remedy", "Refer the inspected deposit for independent review."),
            ("POST", "/vendor-artisan/bookings/hold", "Reserve capacity on a versioned offering."),
            ("POST", "/vendor-artisan/bookings/{id}/accept", "Reverify and confirm locked terms."),
            ("POST", "/vendor-artisan/bookings/{id}/cancel", "Release unstarted capacity as buyer."),
            ("GET", "/vendor-artisan/services", "Marketplace service search with current eligibility and policy checks."),
            ("GET", "/vendor-artisan/services/{id}", "Read an approved service without qualification documents."),
            ("GET", "/vendor-artisan/storefronts", "Marketplace only. Search profiles bound to current eligible listings."),
            ("GET", "/vendor-artisan/storefronts/{id}", "Marketplace only. Current public revision without private workspace details."),
            ("GET", "/vendor-artisan/storefronts/{id}/image", "Marketplace only. Resolve a public image by approved version and position."),
            ("GET", "/vendor-artisan/categories", "Marketplace only. Redacted navigation across the two role trees and approved aliases."),
            ("GET", "/vendor-artisan/products", "Marketplace listing search with effective policy, role and availability checks."),
            ("GET", "/vendor-artisan/products/{id}", "Marketplace readback of an eligible product."),
            ("GET", "/vendor-artisan/products/{id}/image", "Marketplace only. Resolve a scanned image of a currently approved product."),
            ("GET", "/vendor-artisan/artisans", "Public-safe Artisan profile search. Marketplace is the only permitted caller. Returns public profile IDs, no account IDs or contact details."),
            ("GET", "/work-requests/by-assignment/{id}", "Work request projection for a Business assignment (business-operations-service, admin-service)."),
            ("POST", "/accounts/{id}/status", "Apply an exact case, restriction and organisation for an assigned Artisan account (admin-service). Business can only confirm the matching status receipt."),
        ],
        "events": {
            "artisan.onboarding.started.v1": ("onboarding_flow", {"flow_id": UUID, "workspace_id": UUID, "roles": {"type": "array", "minItems": 1, "maxItems": 2, "uniqueItems": True, "items": {"enum": ["VENDOR", "ARTISAN"]}}}, ["flow_id", "workspace_id", "roles"]),
            "artisan.report.ready.v1": ("report", {"id":UUID,"view":{"enum":["VENDOR","ARTISAN","ALL"]}}, ["id","view"]),
            "artisan.metric_projection.updated.v1": ("workspace", {"id":UUID,"version":I}, ["id","version"]),
            "artisan.package.published.v1": ("mixed_package", {"id":UUID,"version":I}, ["id","version"]),
            "artisan.component.changed.v1": ("service_booking", {"id":UUID,"checkout_ref":UUID,"state":S}, ["id","checkout_ref","state"]),
            "artisan.combined_checkout.changed.v1": ("commerce_hold", {"checkout_ref":UUID,"state":S}, ["checkout_ref","state"]),
            "artisan.invoice.issued.v1": ("commercial_invoice", {"id":UUID,"state":{"const":"ISSUED"},"version":I}, ["id","state","version"]),
            "artisan.obligation.changed.v1": ("commercial_invoice", {"id":UUID,"state":{"enum":["CREDITED","OVERDUE"]},"version":I}, ["id","state","version"]),
            "artisan.custom_order.changed.v1": ("custom_order", {"id":UUID,"state":S,"version":I}, ["id","state","version"]),
            "artisan.production.started.v1": ("custom_order", {"id":UUID,"state":S,"version":I}, ["id","state","version"]),
            "artisan.production.completed.v1": ("custom_order", {"id":UUID,"state":S,"version":I}, ["id","state","version"]),
            "artisan.quality.rejected.v1": ("custom_order", {"id":UUID,"state":S,"version":I}, ["id","state","version"]),
            "artisan.inventory.changed.v1": ("stock_alert", {"id":UUID,"kind":{"enum":["REORDER","EXPIRED"]}}, ["id","kind"]),
            "artisan.reservation.expired.v1": ("stock_reservation", {"id":UUID}, ["id"]),
            "artisan.inventory.valued.v1": ("stock_valuation", {"id":UUID,"workspace_id":UUID}, ["id","workspace_id"]),
            "artisan.warehouse.transfer_changed.v1": ("warehouse_transfer", {"workspace_id":UUID,"transfer_id":UUID,"version":I,"state":S}, ["workspace_id","transfer_id","version","state"]),
            "artisan.category.eligibility_changed.v1": ("category_case", {"workspace_id": UUID, "role": S, "category_key": S, "state": S, "version": I, "reason": S}, ["workspace_id","role","category_key","state","version","reason"]),
            "artisan.role.state_changed.v1": ("role_grant", {"role_id": UUID, "workspace_id": UUID, "role": S, "state": S, "version": I, "reason": S}, ["role_id","workspace_id","role","state","version","reason"]),
            "artisan.role.application_submitted.v1": ("onboarding_flow", {"flow_id":UUID,"workspace_id":UUID,"role":{"enum":["VENDOR","ARTISAN"]}}, ["flow_id","workspace_id","role"]),
            "artisan.onboarding.submitted.v1": ("onboarding_flow", {"flow_id": UUID, "workspace_id": UUID, "roles": {"type": "array", "minItems": 1, "maxItems": 2, "uniqueItems": True, "items": {"enum": ["VENDOR", "ARTISAN"]}}}, ["flow_id", "workspace_id", "roles"]),
            "artisan.pos.receipt_changed.v1": ("pos_receipt", {"id":UUID,"state":{"enum":["RECORDED","REVIEW","DISMISS","VOID","RETURN"]}}, ["id","state"]),
            "artisan.pos.shift_reconciled.v1": ("pos_shift", {"id":UUID,"state":{"enum":["VARIANCE","CLOSED"]}}, ["id","state"]),
            "artisan.privacy.changed.v1": ("privacy_request", {"id":UUID,"version":I,"state":S}, ["id","version","state"]),
            "artisan.storefront.changed.v1": ("public_profile", {"id":UUID,"state":S,"version":I}, ["id","state","version"]),
            "artisan.transport.changed.v1": ("transport_job", {"id":UUID,"shipment_id":UUID,"state":S,"version":I}, ["id","shipment_id","state","version"]),
            "artisan.command.committed.v1": ("command", {"command_id":UUID,"method":{"enum":["POST","PUT","PATCH","DELETE"]},"status_code":{"type":"integer","minimum":200,"maximum":299}}, ["command_id","method","status_code"]),
            "artisan.field.changed.v1": ("field_record", {"id":UUID,"action":S}, ["id","action"]),
            "artisan.communication.changed.v1": ("communication_grant", {"id":UUID,"state":S}, ["id","state"]),
            "artisan.taxonomy.applied.v1": ("publication_policy", {"id":UUID,"type_id":UUID,"schema_version":I,"revision":I,"effective_at":{"type":"string","format":"date-time"},"retired":B,"digest":{"type":"string","pattern":"^[a-f0-9]{64}$"}}, ["id","type_id","schema_version","revision","effective_at","retired","digest"]),
            "artisan.taxonomy.effective.v1": ("publication_policy", {"id":UUID,"type_id":UUID,"revision":I,"retired":B}, ["id","type_id","revision","retired"]),
            "artisan.managed_supply.changed.v1": ("managed_supply", {"id":UUID,"command_id":UUID,"version":I,"state":S}, ["id","command_id","version","state"]),
            "artisan.project_supply.changed.v1": ("project_supply", {"id":UUID,"action":S,"version":I}, ["id","action","version"]),
            "artisan.promotion.changed.v1": ("promotion", {"id":UUID,"action":{"enum":["created","withdrawn"]}}, ["id","action"]),
            "artisan.price_book.changed.v1": ("price_book", {"product_id": UUID, "product_version": I, "sku_id": UUID, "version": I}, ["product_id", "product_version", "sku_id", "version"]),
            "artisan.rfq.changed.v1": ("rfq", {"id":UUID,"version":I,"state":{"enum":["OPEN","PARTIALLY_AWARDED","AWARDED","CANCELLED","EXPIRED"]}}, ["id","version","state"]),
            "artisan.supplier.changed.v1": ("supplier_profile", {"id":UUID,"version":I,"state":{"enum":["ACTIVE","ERASED"]}}, ["id","version","state"]),
            "artisan.customer_preference.changed.v1": ("seller_order", {"order_id":UUID,"version":I,"state":{"enum":["ACTIVE","REVOKED","EXPIRED"]}}, ["order_id","version","state"]),
            "artisan.relationship.changed.v1": ("provider_contact", {"id":UUID,"version":I,"state":{"enum":["ACTIVE","RESTRICTED","ERASED"]}}, ["id","version","state"]),
            "artisan.consent.revoked.v1": ("provider_contact", {"id":UUID,"version":I}, ["id","version"]),
            "artisan.supply_phase.overdue.v1": ("supply_agreement", {"id":UUID,"due_at":TIME}, ["id","due_at"]),
            "artisan.supply_agreement.changed.v1": ("supply_agreement", {"id":UUID,"state":{"enum":["PROPOSED","AGREED","DECLINED","SUPERSEDED"]}}, ["id","state"]),
            "artisan.bid.changed.v1": ("supplier_bid", {"id":UUID,"version":I,"state":{"enum":["SUBMITTED","WITHDRAWN","AWARDED"]}}, ["id","version","state"]),
            "artisan.purchase_order.changed.v1": ("purchase_order", {"id":UUID,"version":I,"state":{"enum":["APPROVED","PARTIALLY_RECEIVED","RECEIVED","MATCHED","CANCELLED","OVERDUE"]}}, ["id","version","state"]),
            "artisan.session.revoked.v1": ("account",{"scope":{"enum":["ONE","ALL"]},"count":{"type":"integer","minimum":1}},["scope","count"]),
            "artisan.account.security_changed.v1": ("account",{"account_id":UUID,"action":{"enum":["RECOVERY","EMAIL_CHANGE"]}},["account_id","action"]),
            "artisan.product.changed.v1": ("product",{"id":UUID,"version":I,"state":S,"variant_ids":UUIDS},["id","version","state","variant_ids"]),
            "artisan.product_recall.changed.v1": ("product_recall", {"product_id":UUID,"product_version":I,"state":{"enum":["PENDING","RECALLED","CLEARED"]}}, ["product_id","product_version","state"]),
            "artisan.timesheet.changed.v1": ("timesheet", {"id":UUID,"assignment_id":UUID,"state":{"enum":["SUBMITTED","APPROVED","RETURNED"]}}, ["id","assignment_id","state"]),
            "artisan.workforce_alert.changed.v1": ("workforce_alert", {"id":UUID,"kind":{"enum":["QUALIFICATION_EXPIRING","SHIFT_ENDING","QUALIFICATION_LOST"]}}, ["id","kind"]),
            "artisan.crew.changed.v1": ("service_booking", {"id":UUID,"version":I,"crew_size":I,"action":{"enum":["ASSIGNED","REPLACED","RELEASED"]}}, ["id","version","crew_size"]),
            "artisan.attendance.recorded.v1": ("crew_assignment", {"id":UUID,"action":{"enum":["arrive","depart"]},"at":TIME}, ["id","action","at"]),
            "artisan.workforce.changed.v1": ("staff_unit", {"id":UUID,"workspace_id":UUID,"version":I,"state":{"enum":["CREATED","RENAMED","RETIRED"]}}, ["id","workspace_id","version","state"]),
            "artisan.placement.changed.v1": ("staff_placement", {"id":UUID,"workspace_id":UUID,"version":I,"state":{"enum":["ASSIGNED"]}}, ["id","workspace_id","version","state"]),
            "artisan.membership.changed.v1": ("staff_membership", {"id":UUID,"workspace_id":UUID,"version":I,"state":{"enum":["INVITED","ACTIVE","DECLINED","REVOKED","EXPIRED"]}}, ["id","workspace_id","version","state"]),
            "artisan.invitation.changed.v1": ("job_request", {"id":UUID,"version":I,"state":{"enum":["OPEN","INTEREST","INVITATION_ACCEPTED","CANCELLED","DECLINED","WITHDRAWN","EXPIRED"]}}, ["id","version","state"]),
            "artisan.service_quote.locked.v1": ("service_booking", {"id":UUID,"version":I,"state":{"enum":["LOCKED"]}}, ["id","version","state"]),
            "artisan.job_request.changed.v1": ("job_request", {"id":UUID,"version":I,"state":{"enum":["OPEN","ASSESSED","QUOTED","CANCELLED","DECLINED","ACCEPTED","WITHDRAWN","EXPIRED"]}}, ["id","version","state"]),
            "artisan.emergency.availability.v1": ("service_offering", {"id":UUID,"version":I,"state":{"enum":["AVAILABLE","PAUSED"]}}, ["id","version","state"]),
            "artisan.emergency.changed.v1": ("job_request", {"id":UUID,"version":I,"state":{"enum":["OPEN","ASSESSED","QUOTED","CANCELLED","DECLINED","ACCEPTED","WITHDRAWN","EXPIRED"]}}, ["id","version","state"]),
            "artisan.emergency_cap.raised.v1": ("service_visit", {"booking_id":UUID,"version":I}, ["booking_id","version"]),
            "artisan.variation.changed.v1": ("service_visit", {"booking_id":UUID,"version":I,"action":{"enum":["propose-change","approve-change","decline-change","withdraw-change"]}}, ["booking_id","version","action"]),
            "artisan.visit.changed.v1": ("service_visit", {"id":UUID,"version":I,"state":{"enum":["SCHEDULED","CHECKED_IN","WORKING","PAUSED","SUBMITTED","REWORK","COMPLETED","ACCESS_DENIED","NO_SHOW"]}}, ["id","version","state"]),
            "artisan.service_warranty.changed.v1": ("service_warranty", {"warranty_id":UUID,"action":{"enum":["offer","approve","decline","extend","transfer","cancel_transfer","expire","escalate"]},"version":I,"claim_id":UUID}, ["warranty_id","action","version"]),
            "artisan.asset.serviced.v1": ("asset_service", {"id":UUID,"state":{"enum":["RECORDED","DUE"]}}, ["id","state"]),
            "artisan.workmanship.changed.v1": ("workmanship", {"booking_id":UUID,"state":{"enum":["ACTIVE","EXPIRED"]}}, ["booking_id","state"]),
            "artisan.workmanship_claim.changed.v1": ("workmanship_claim", {"id":UUID,"warranty_id":UUID,"version":I,"state":{"type":"string","enum":["SUBMITTED","INSPECTED","PROPOSED","REJECTED","APPEALED","ACCEPTED"]}}, ["id","warranty_id","version","state"]),
            "artisan.contract.changed.v1": ("service_contract", {"id":UUID,"version":I,"state":{"enum":["ACTIVE","PAUSED","TERMINATED"]}}, ["id","version","state"]),
            "artisan.occurrence.alert.v1": ("service_booking", {"id":UUID,"slot_id":UUID,"kind":{"enum":["DUE","SUSPENDED","MISSED"]}}, ["id","slot_id","kind"]),
            "artisan.slot.changed.v1": ("service_slot", {"id":UUID,"version":I,"service_id":UUID,"state":{"enum":["LISTED","CLOSED","EXPIRED"]}}, ["id","version","service_id","state"]),
            "artisan.booking.changed.v1": ("service_booking", {"id":UUID,"version":I,"service_id":UUID,"state":{"enum":["HELD","CANCELLED","CONFIRMED","EXPIRED"]}}, ["id","version","service_id","state"]),
            "artisan.service.published.v1": ("service_offering", {"id":UUID,"version":I,"service_type_id":UUID}, ["id","version","service_type_id"]),
            "artisan.service.withdrawn.v1": ("service_offering", {"id":UUID,"version":I,"service_type_id":UUID}, ["id","version","service_type_id"]),
            "artisan.product_claim.changed.v1": ("product_claim", {"id":UUID,"warranty_id":UUID,"version":I,"response_overdue":{"type":"boolean"},"state":{"type":"string","enum":["SUBMITTED","INSPECTED","PROPOSED","REJECTED","APPEALED","ACCEPTED"]}}, ["id","warranty_id","version","state"]),
            "artisan.product_warranty.changed.v1": ("product_warranty", {"shipment_id":UUID,"version":I,"state":{"type":"string","enum":["ACTIVE","EXPIRED"]}}, ["shipment_id","version","state"]),
            "artisan.return.changed.v1": ("goods_return", {"id":UUID,"shipment_id":UUID,"version":I,"state":{"type":"string","enum":["REQUESTED","AUTHORIZED","RECEIVED","INSPECTED","REPLACED","DECLINED","PENDING_PAYMENT","REFUNDED","FAILED"]}}, ["id","shipment_id","version","state"]),
            "artisan.return.overdue.v1": ("goods_return", {"id":UUID,"shipment_id":UUID,"version":I,"state":{"type":"string","enum":["REQUESTED","AUTHORIZED","RECEIVED","INSPECTED","PENDING_PAYMENT","FAILED"]}}, ["id","shipment_id","version","state"]),
            "artisan.equipment.condition_changed.v1": ("equipment", {"id":UUID,"version":I,"state":S}, ["id","version","state"]),
            "artisan.insurance.changed.v1": ("policy", {"id":UUID,"status":S}, ["id","status"]),
            "artisan.incident.reported.v1": ("incident", {"id":UUID,"role":S}, ["id","role"]),
            "artisan.complaint.filed.v1": ("feedback", {"id":UUID,"kind":S,"role":S}, ["id","kind","role"]),
            "artisan.claim.changed.v1": ("insurance_claim", {"id":UUID,"state":S,"version":I}, ["id","state","version"]),
            "artisan.review.submitted.v1": ("feedback", {"id":UUID,"kind":S,"role":S}, ["id","kind","role"]),
            "artisan.remediation.changed.v1": ("remediation", {"id":UUID,"role":S,"state":S}, ["id","role","state"]),
            "artisan.review.moderated.v1": ("feedback", {"id":UUID,"kind":S,"role":S}, ["id","kind","role"]),
            "artisan.fraud.flagged.v1": ("feedback", {"id":UUID,"kind":S,"role":S}, ["id","kind","role"]),
            "artisan.restriction.changed.v1": ("category_case", {"id":UUID,"version":I,"state":S}, ["id","version","state"]),
            "artisan.rental.state_changed.v1": ("rental", {"id":UUID,"version":I,"state":S}, ["id","version","state"]),
            "artisan.shipment.changed.v1": ("shipment", {"shipment_id":UUID,"order_id":UUID,"version":I,"state":{"type":"string","enum":["PICKED","PACKED","READY","ACCEPTED","SHORTAGE","DAMAGED","CANCELLED"]}}, ["shipment_id","order_id","version","state"]),
            "artisan.order_line.changed.v1": ("order_line", {"order_id":UUID,"version":I,"state":{"enum":["AWAITING_SELLER","AWAITING_PAYMENT","PAYMENT_PENDING","PAID","PICKED","PACKED","READY","PARTIAL","ACCEPTED","SHORTAGE","DAMAGED","CANCELLED","EXPIRED","CANCELLATION_PENDING"]},"cancellation":{"enum":["REQUESTED","DECLINED","PENDING_PAYMENT","FAILED","REFUNDED","REVIEW"]}}, ["order_id","version","state"]),
            "artisan.seller_order.updated.v1": ("seller_order", {"checkout_ref":UUID,"version":I,"state":{"type":"string","enum":["AWAITING_SELLER","AWAITING_PAYMENT","CANCELLED","EXPIRED","PAYMENT_PENDING","PAID","PARTIAL","COLLECTED","EXCEPTION"]}}, ["checkout_ref","version","state"]),
            "artisan.commerce_quote.updated.v1": ("commerce_quote", {"checkout_ref": UUID, "state": {"type": "string", "enum": ["LOCKED", "EXPIRED"]}, "expires_at": TIME}, ["checkout_ref", "state", "expires_at"]),
            "artisan.commerce_hold.updated.v1": ("commerce_hold", {"checkout_ref": UUID, "quote_id": UUID, "state": {"type": "string", "enum": ["HELD", "CANCELLED", "EXPIRED", "PAYMENT_PENDING", "PAID"]}, "expires_at": TIME}, ["checkout_ref", "quote_id", "state", "expires_at"]),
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
            ("POST", "/contractor-companies", "actor", "Register a contractor company dossier as its verified principal. Supply two distinct scanned restricted documents.", {"registered_name":S,"registration_media_id":UUID,"signatory_media_id":UUID}, 201),
            ("GET", "/contractor-companies/{id}", "actor", "Read your company status from Verification. Document IDs and evidence remain private.", None, 200),
            ("POST", "/contractor-companies/{id}/submit", "actor", "Submit an exact company dossier for business and signatory verification.", {"digest":S}, 202),
            ("GET", "/inspection-requests", "actor", "Pending BOQ or handover review references for the assigned verified inspector. Source and credential checks repeat at review.", None, 200),
            ("GET", "/contractor-engagements", "actor", "Read your approved contractor or inspector engagements, current schedule and supply progress.", None, 200),
            ("POST", "/construction-tenders", "actor", "Open a private construction invitation issued to you by the property source. Company grants require current authority to act for the named company.", {"grant_id":UUID,"source_domain":{"enum":["business-operations","individual-owner","marketplace"]},"digest":S}, 201),
            ("GET", "/construction-tenders/{id}", "actor", "Inspect your private invitation with live grant and credential checks.", None, 200),
            ("POST", "/construction-tenders/{id}/accept", "actor", "Accept the unchanged invitation once and establish the approved project contract.", {"grant_id":UUID,"source_domain":{"enum":["business-operations","individual-owner","marketplace"]},"digest":S}, 201),
            ("POST", "/construction-tenders/{id}/decline", "actor", "Permanently decline an unchanged invitation without granting contract access.", {"grant_id":UUID,"source_domain":{"enum":["business-operations","individual-owner","marketplace"]},"digest":S}, 200),
            ("GET", "/project-contracts", "actor", "Read your contracts, current bill of quantities and independent reviews. Use the last ID as the next cursor.", None, 200),
            ("POST", "/project-contracts", "actor", "Accept a direct individual grant as the verified principal. Company grants use the named construction tender.", {"grant_id":UUID,"source_domain":{"enum":["business-operations","individual-owner","marketplace"]},"digest":S}, 201),
            ("POST", "/project-contracts/{id}/boq", "actor", "Propose materials, trade packages or a precise equipment hire. For equipment set quantity to hire duration in listing units and include tax and refundable deposit in the ceiling. To replace a specification before any invitation, include the previous approved digest and reason in variation. Renew inspector and property source approval.", {"version":I,"variation":{"type":"object","properties":{"previous_digest":S,"reason":S},"required":["previous_digest","reason"],"additionalProperties":False},"lines":{"type":"array","minItems":1,"maxItems":100,"items":{"type":"object","properties":{"id":UUID,"kind":{"enum":["MATERIAL","TRADE","EQUIPMENT"]},"equipment":{"type":"object","properties":{"equipment_id":UUID,"listing_version":I,"starts_at":TIME,"deadline":TIME,"rental_tax_minor":I,"rental_deposit_minor":I},"required":["equipment_id","listing_version","starts_at","deadline","rental_tax_minor","rental_deposit_minor"],"additionalProperties":False},"type_id":UUID,"specification":S,"unit":S,"quantity":S,"ceiling_minor":I,"invoice_required":B},"required":["id","kind","type_id","specification","unit","quantity","ceiling_minor"],"additionalProperties":False}}}, 200),
            ("GET", "/project-contracts/{id}/site", "actor", "Stages, planned units, papers and changes of a customer's project, as its contractor or inspector. The customer is not named.", None, 200),
            ("POST", "/project-contracts/{id}/site", "actor", "One step on site. The contractor may START and REPORT a stage, ASK_CHANGE and ADD_FILES; the inspector may PASS or FAIL a reported stage and ADD_FILES. A report pays nobody.", {"action":{"enum":["START","REPORT","ASK_CHANGE","ADD_FILES","PASS","FAIL"]},"milestone_id":UUID,"version":I,"percent":I,"text":S,"files":{"type":"array","maxItems":20,"items":{"type":"object","properties":{"kind":{"enum":["SURVEY","DESIGN","STRUCTURAL","APPROVAL","QUANTITIES","SOIL","ENVIRONMENT","PHOTO","VIDEO","WALKTHROUGH","REPORT","CERTIFICATE","WARRANTY","MANUAL","OTHER"]},"title":S,"media_id":UUID,"replaces":UUID,"captured_at":TIME,"latitude":{"type":"number"},"longitude":{"type":"number"}},"required":["kind","title","media_id"],"additionalProperties":False}},"change":{"type":"object","properties":{"kind":{"enum":["SCOPE","COST","TIME"]},"reason":S,"amount_minor":I,"ends_on":{"type":"string","format":"date"}},"additionalProperties":False}}, 200),
            ("GET", "/project-contracts/{id}/site/files/{file_id}", "actor", "A short-lived link to one paper or picture of the project.", None, 200),
            ("GET", "/project-contracts/{id}/defects", "actor", "Read up to 100 current construction defects as the assigned verified contractor or inspector. Use the last reference as before.", None, 200),
            ("POST", "/project-contracts/{id}/defects/repair", "actor", "Principal contractor records a remedy against the exact report or returned finding.", {"reference":UUID,"version":I,"digest":S,"detail":S}, 200),
            ("POST", "/project-contracts/{id}/defects/review", "actor", "Independent inspector resolves or returns the precise repair. No spending or supply access.", {"reference":UUID,"version":I,"digest":S,"detail":S,"decision":{"enum":["RESOLVED","RETURNED"]}}, 200),
            ("GET", "/project-contracts/{id}/handover", "actor", "Read current reconciled supply outcomes, contract version and handover findings as contractor or inspector.", None, 200),
            ("POST", "/project-contracts/{id}/handover", "actor", "Principal contractor proposes handover against the current contract version and live outcome digest.", {"version":I,"digest":S,"reason":S}, 200),
            ("POST", "/project-contracts/{id}/handover/review", "actor", "Independent inspector approves or returns the exact proposal with findings.", {"version":I,"digest":S,"decision":{"enum":["APPROVED","RETURNED"]},"reason":S}, 200),
            ("POST", "/project-contracts/{id}/review", "actor", "A different verified inspector approves or returns the precise schedule. The property source retains spending authority.", {"version":I,"digest":S,"decision":{"enum":["APPROVED","RETURNED"]},"reason":S}, 200),
            ("POST", "/communications/contexts", "actor", "Request access to an existing commercial context.", {"resource_type":S,"resource_id":UUID}, 202),
            ("GET", "/communications/contexts", "actor", "List currently authorized communication contexts. Use next_before for the next page.", None, 200),
            ("POST", "/communications/contexts/{id}/consent", "actor", "Set or revoke your own voice, video and direct exchange preferences for one grant pair.", {"grant_id":UUID,"peer_grant_id":UUID,"consent_version":{"type":"integer","minimum":0},"voice":B,"video":B,"direct_exchange":B}, 202),
            ("GET", "/communications/contexts/{id}", "actor", "Read the current participant grant and verified CF Meet reference.", None, 200),
            ("POST", "/communications/contexts/{id}/participants/revoke", "actor", "Revoke your own communication grant and queue external removal.", {"grant_id":UUID}, 202),
            ("POST", "/project-supply/requests", "actor", "Open a private material tender against the source-approved BOQ line.", {"contract_id":UUID,"digest":S,"line_id":UUID,"listing_ids":UUIDS,"deadline":TIME}, 201),
            ("POST", "/project-supply/work-packages", "actor", "Request one scoped trade package. Whole construction cannot be assigned here.", {"contract_id":UUID,"digest":S,"line_id":UUID,"listing_ids":UUIDS,"deadline":TIME,"region":S,"property_type":S,"access":S}, 201),
            ("GET", "/project-supply/{id}", "actor", "Read project offers, work or project material balances.", None, 200),
            ("POST", "/project-supply/evidence", "actor", "Assigned inspector only. Read a temporary link for the current report and a zero-based photo index within BEFORE or AFTER.", PROJECT_PHOTO, 200),
            ("POST", "/project-supply/{id}/declarations", "actor", "Declare a contractor or inspector interest in the current request or a particular material offer.", {**CONFLICT_DECLARATION,"resource_kind":{"type":"string","enum":["PROJECT_REQUEST","PROJECT_OFFER"]}}, 201),
            ("POST", "/project-supply/{id}/awards", "actor", "Award one exact offer and reserve the goods within the spending and quantity ceiling.", {"version":I,"offer_id":UUID,"amount_minor":I}, 201),
            ("POST", "/project-supply/{id}/receipts", "actor", "Record a partial site delivery with action RECEIVE.", {"version":I,"order_id":UUID,"reference":UUID,"action":S,"quantity":S,"reason":S}, 200),
            ("POST", "/project-supply/{id}/match-invoice", "actor", "Principal contractor only. Match a supplier invoice against immutable order terms and full receipts.", {"order_id":UUID,"version":I,"invoice_id":UUID,"digest":S}, 200),
            ("POST", "/project-supply/{id}/usage", "actor", "Record site CONSUME, WASTE, LOSS or RETURN against received quantities.", {"version":I,"order_id":UUID,"reference":UUID,"action":S,"quantity":S,"reason":S}, 200),
            ("POST", "/project-supply/{id}/accept", "actor", "Accept the priced and authorized trade scope.", {"version":I,"digest":S}, 200),
            ("POST", "/project-supply/{id}/cancel", "actor", "Cancel an unaccepted trade request.", {"version":I,"reason":S}, 200),
            ("POST", "/project-supply/{id}/visit/authorize", "actor", "Use the visit booking ID. The contractor controls entry. Only the independent inspector can decide the submitted trade report.", {"version":I,"code":S}, 200),
            ("POST", "/project-supply/{id}/visit/revoke", "actor", "Use the visit booking ID. The contractor controls entry. Only the independent inspector can decide the submitted trade report.", {"version":I}, 200),
            ("POST", "/project-supply/{id}/visit/accept", "actor", "Use the visit booking ID. The contractor controls entry. Only the independent inspector can decide the submitted trade report.", {"version":I,"digest":S,"detail":S}, 200),
            ("POST", "/project-supply/{id}/visit/rework", "actor", "Use the visit booking ID. The contractor controls entry. Only the independent inspector can decide the submitted trade report.", {"version":I,"digest":S,"detail":S}, 200),
            ("GET", "/owner-engagements", "actor", "Individual Owner professional appointments naming this professional (owner.professional_appointment.updated.v1).", None, 200),
            ("GET", "/owner-engagements/{id}", "actor", "One owner engagement with the updates sent to the owner.", None, 200),
            ("POST", "/owner-engagements/{id}/updates", "actor", "Quote, decline, start or submit a signed report. REPORT requires a current credential and restricted, clean document evidence from the original professional account. Owner validates each referenced file through signed metadata readback after professional.engagement.updated.v1.", {"type": S, "quote_amount_minor": I, "quote_valid_until": TIME, "conflict_declared": B, "conflict_note": S, "report_media_id": UUID, "report_signed": B, "findings": {"type": "array", "maxItems": 100, "items": {"type": "object"}}}, 201),
        ],
        "internal": [
            ("GET", "/professionals/search", "Directory search of verified, listed professionals (query: profession, region, language, limit); no contact details (property-manager-service, individual-owner-service, business-operations-service)."),
            ("GET", "/professionals/project-contracts/{id}/defects", "Matching signed property source and delegated actor only. Read post-handover findings, optionally before a reference."),
            ("POST", "/professionals/project-contracts/{id}/defects", "Open a general defect under the matching accepted handover with reference, acceptance_id, handover_digest and issue. Requires a signed delegated property source."),
            ("GET", "/professionals/project-contracts/{id}/handover", "Only the matching signed property source can retrieve the current independently approved handover."),
            ("GET", "/professionals/owner-engagements/{id}/updates/{update_id}/evidence", "Read the recorded report digest and freshly checked restricted file metadata. No file access grant or download. Caller individual-owner-service only."),
            ("GET", "/professionals/project-contracts/{id}/schedule", "Read an independently reviewed schedule as its signed property source. Provider also requires live approval of the exact digest from that source."),
            ("GET", "/professionals/{id}/credential", "Credential readback (business-operations-service, admin-service, property-manager-service, individual-owner-service)."),
            ("POST", "/accounts/{id}/status", "Suspend or reactivate a professional account (business-operations-service, admin-service)."),
        ],
        "events": {
            "professional.project_defect.changed.v1": ("project_defect", {"id":UUID,"contract_id":UUID,"version":I,"state":{"enum":["REPORTED","REPAIRED","RETURNED","RESOLVED"]}}, ["id","contract_id","version","state"]),
            "professional.project_handover.changed.v1": ("project_handover", {"id":UUID,"report_id":UUID,"version":I,"state":{"enum":["PROPOSED","RETURNED","APPROVED"]}}, ["id","report_id","version","state"]),
            "professional.project_progress.changed.v1": ("project_progress", {"id":UUID,"version":I,"state":{"enum":["IN_PROGRESS","DOCUMENTED","REVIEW","AUTHORITY_CHANGED","UNAVAILABLE","EXPIRED"]}}, ["id","version","state"]),
            "professional.contractor_engagement.changed.v1": ("contractor_engagement", {"id":UUID,"version":I,"state":{"enum":["OPEN","ACCEPTED","DECLINED"]}}, ["id","version","state"]),
            "professional.project_supply.changed.v1": ("project_supply", {"id":UUID,"version":I,"state":{"enum":["ACCEPTED","PROPOSED","RETURNED","APPROVED"]}}, ["id","version","state"]),
            "professional.credential.updated.v1": ("account", {"account_id": UUID, "state": S, "verification_id": UUID, "expires_at": TIME}, ["account_id", "state"]),
            "professional.appointment.updated.v1": ("appointment", {"appointment_id": UUID, "business_appointment_id": UUID, "organisation_id": UUID, "state": S, "action": S}, ["appointment_id", "state"]),
            "professional.certification.updated.v1": ("certification_request", {"certification_request_id": UUID, "business_certification_id": UUID, "organisation_id": UUID, "state": S, "action": S}, ["certification_request_id", "state"]),
            # Consumed by individual-owner-service (owner consumer contract, event family 6).
            "professional.engagement.updated.v1": ("owner_engagement", {"appointment_id": UUID, "professional_ref": UUID, "type": {"type": "string", "enum": ["QUOTE", "DECLINE", "START", "REPORT"]}, "external_ref": {"type": "string", "maxLength": 128}, "quote_amount_minor": {"type": "integer", "minimum": 1}, "quote_valid_until": TIME, "licence_ref": {"type": "string", "maxLength": 128}, "conflict_declared": B, "conflict_note": {"type": "string", "maxLength": 1000}, "report_media_id": UUID, "report_signed": B, "report_proof_version": {"type":"integer","const":1}, "findings": {"type": "array", "maxItems": 100, "items": {"type": "object", "properties": {"ref": {"type": "string", "minLength": 1, "maxLength": 128}, "category": {"type": "string", "pattern": "^[A-Z][A-Z0-9_]{1,39}$"}, "severity": {"type": "string", "enum": ["INFO", "LOW", "MEDIUM", "HIGH", "BLOCKING"]}, "summary": {"type": "string", "minLength": 1, "maxLength": 2000}, "media_id": UUID}, "required": ["ref", "category", "severity", "summary"]}}}, ["appointment_id", "professional_ref", "type"]),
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
            ("POST", "/cases/{id}/propose", "actor", "Assigned reviewer proposes an outcome. COMPANY_WORKSPACE requires the exact version and evidence_digest from the claimed case.", {"version": I, "outcome": S, "rationale": S, "evidence_digest": S}, 200),
            ("POST", "/restrictions", "actor", "Reviewer proposes a restriction grounded in a decided case.", {"case_id": UUID, "subject_service": S, "subject_account_id": UUID, "reason": S}, 201),
            ("POST", "/cases/{id}/return", "actor", "Supervisor returns a proposal for rework.", {"reason": S}, 200),
            ("GET", "/vendor-artisan/category-requests", "actor", "Review open Provider catalogue suggestions.", None, 200),
            ("POST", "/vendor-artisan/categories/drafts", "actor", "Reviewer creates an immutable policy draft.", {"category_type_id": UUID, "role": S, "schema_version": I, "version": I, "effective_at": TIME, "retired": B, "request_id":UUID, "display":{"type":"object","additionalProperties":False,"required":["icon","order","labels"],"properties":{"icon":{"type":"string","pattern":"^[a-z][a-z0-9_-]{1,39}$"},"order":{"type":"integer","minimum":1,"maximum":10000},"labels":{"type":"object","minProperties":1,"maxProperties":20,"additionalProperties":S}}}, "risk_tier":{"type":"string","enum":["STANDARD","ELEVATED","RESTRICTED"]}, "allowed_regions":{"type":"array","uniqueItems":True,"items":S}, "sale_units":{"type":"array","uniqueItems":True,"items":S}, "allowed_grades":{"type":"array","uniqueItems":True,"items":S}, "aliases":{"type":"array","items":S},"brands":{"type":"array","items":S},"collections":{"type":"array","items":S}, "listing_modes": {"type":"array","items":S}, "conditions": {"type":"array","items":S}, "required_proofs": {"type":"array","uniqueItems":True,"items":{"type":"string","enum":["LEGAL","CATEGORY","CERTIFICATION","SAFETY","INSPECTION"]}}, "required_cover":{"type":"array","uniqueItems":True,"items":S}}, 201),
            ("GET", "/vendor-artisan/accounts", "actor", "Read the Provider accounts queue and enforcement receipts. Use the last ID as the next cursor.", None, 200),
            ("GET", "/vendor-artisan/worker-observations", "actor", "Reviewer or supervisor reads per-operation attempts, failures and elapsed time. No payloads or failure messages.", None, 200),
            ("GET", "/vendor-artisan/reconciliation/{id}", "actor", "Reviewer or supervisor reads one Provider outbox observation and replay history.", None, 200),
            ("POST", "/vendor-artisan/reconciliation/{id}/propose", "actor", "Reviewer proposes one requeue against a matching dead event.", {"dead_at":TIME,"reason_code":{"enum":["BROKER_RECOVERED","CONTRACT_REPAIRED","ACL_RESTORED"]}}, 201),
            ("POST", "/vendor-artisan/commands/{id}/decide", "actor", "A different supervisor approves or rejects the event replay using a fresh MFA code.", {"approve":{"type":"boolean"}}, 200),
            ("POST", "/vendor-artisan/listings/{id}/document", "actor", "Assigned reviewer only. Request a short-lived link for a product document in a current case, using a zero-based index. Inspection uses index zero.", {"version":I,"purpose":{"type":"string","enum":["INSPECTION","CERTIFICATION","SAFETY"]},"index":{"type":"integer","minimum":0,"maximum":19}}, 200),
            ("GET", "/vendor-artisan/roles/{id}/oversight", "actor", "Read the company and worker verification references linked to this Admin eligibility case. Use the last worker check ID as the next cursor.", None, 200),
            ("GET", "/vendor-artisan/privacy", "actor", "Read Provider privacy and closure cases.", None, 200),
            ("GET", "/vendor-artisan/privacy/{id}/holds", "actor", "Read preservation holds by case.", None, 200),
            ("POST", "/vendor-artisan/privacy/{id}/holds", "actor", "Propose a preservation hold on a Provider privacy case.", {"policy_ref":S,"reason":S,"expires_at":TIME}, 201),
            ("POST", "/vendor-artisan/holds/{id}/decide", "actor", "Supervisor checks or lifts a preservation hold after MFA.", {"version":I,"decision":{"enum":["ACTIVE","REJECTED","LIFTED"]},"reason":S}, 200),
            ("GET", "/vendor-artisan/triage", "actor", "Read a specialist queue of existing Provider cases. Reviewers and supervisors see metadata only. Use the last ID as the next cursor.", None, 200),
            ("GET", "/vendor-artisan/categories", "actor", "Read the category eligibility queue. Use the last ID as the next cursor.", None, 200),
            ("GET", "/vendor-artisan/roles", "actor", "Read the Provider roles queue and enforcement receipts. Use the last ID as the next cursor.", None, 200),
            ("GET", "/vendor-artisan/listings", "actor", "Read the Provider listings queue and enforcement receipts. Use the last ID as the next cursor.", None, 200),
            ("GET", "/vendor-artisan/complaints", "actor", "Read the Provider complaints queue and enforcement receipts. Use the last ID as the next cursor.", None, 200),
            ("GET", "/vendor-artisan/recalls", "actor", "Read the Provider recalls queue and enforcement receipts. Use the last ID as the next cursor.", None, 200),
            ("GET", "/vendor-artisan/queue-report", "actor", "Supervisor review outcomes grouped by queue and severity for intake in the chosen half-open RFC3339 interval of up to 93 days.", None, 200),
            ("GET", "/vendor-artisan/escalations", "actor", "Independent supervisor queue of overdue Provider reviews and personal push delivery status. Evidence is excluded.", None, 200),
            ("POST", "/vendor-artisan/escalations/{id}/acknowledge", "actor", "Acknowledge this exact overdue case version with X-MFA-Code. This action does not claim or decide it.", {"version":I}, 200),
            ("GET", "/vendor-artisan/appeals", "actor", "Read the Provider appeals queue and enforcement receipts. Use the last ID as the next cursor.", None, 200),
            ("GET", "/vendor-artisan/categories/{id}", "actor", "Read the category policy draft and decision.", None, 200),
            ("POST", "/vendor-artisan/categories/{id}/submit", "actor", "Author submits the exact policy digest.", {"digest": S}, 200),
            ("POST", "/vendor-artisan/categories/{id}/approve", "actor", "Separate supervisor approves the digest (X-MFA-Code).", {"digest": S, "rationale": S}, 200),
            ("POST", "/vendor-artisan/categories/{id}/reject", "actor", "Separate supervisor rejects the digest (X-MFA-Code).", {"digest": S, "rationale": S}, 200),
            ("POST", "/vendor-artisan/categories/{id}/publish", "actor", "Supervisor publishes an approved rule and verifies Provider acknowledgement.", None, 200),
            ("POST", "/vendor-artisan/categories/{id}/retire", "actor", "Apply an independently approved retirement draft. The ID selects the forward revision with retired set to true.", None, 200),
            ("POST", "/cases/{id}/decide", "actor", "Distinct supervisor decides (X-MFA-Code). COMPANY_WORKSPACE requires the exact version and evidence_digest from the submitted case. A company review records SUPPORTED or DECLINED without enforcement.", {"version": I, "rationale": S, "evidence_digest": S}, 200),
            ("POST", "/restrictions/{id}/approve", "actor", "Distinct supervisor approves; the owning service suspends the account (X-MFA-Code).", {"reason": S}, 200),
            ("POST", "/restrictions/{id}/reject", "actor", "Supervisor rejects a proposed restriction.", {"reason": S}, 200),
            ("POST", "/restrictions/{id}/lift", "actor", "Supervisor lifts a restriction; the owning service reactivates the account (X-MFA-Code).", {"reason": S}, 200),
            ("POST", "/accounts/{id}/roles", "actor", "Replaces the roles of another member of staff (X-MFA-Code). Permission staff.manage; a role that gives permissions you lack cannot be given or taken.", {"roles": {"type": "array", "items": S}, "reason": S}, 200),
            ("GET", "/financial-policy-families", "actor", "Payment Service policy-family readback (scope validation source).", None, 200),
            ("GET", "/financial-policies", "actor", "Authored financial-policy versions (query: state, policy_key, jurisdiction).", None, 200),
            ("GET", "/financial-policies/effective", "actor", "Payment readback of the policy effective now for a scope (query: policy_key, jurisdiction, currency, contract_type, product) with its Admin version.", None, 200),
            ("GET", "/financial-policies/{id}", "actor", "Version with its maker-checker decisions and the Payment readback of the recorded policy.", None, 200),
            ("GET", "/financial-policies/{id}/revenue", "actor", "Finance author or approver operational totals by legal entity from Payment for an activated commerce version, separating allocated, released and journal-posted platform fees.", None, 200),
            ("GET", "/financial-policies/{id}/preview", "actor", "Read-only validation (against Payment families) and field diff versus the Payment-effective policy; returns the content digest to approve.", None, 200),
            ("GET", "/financial-policies/{id}/history", "actor", "Immutable, trigger-captured history of every version change.", None, 200),
            ("POST", "/financial-policies/{id}/activate", "actor", "Activate an APPROVED version exactly once: Payment PutPolicy (approval_ref = Admin approval id, supersedes the live version of the scope) then readback; 200 ACTIVE/ACTIVATION_FAILED, 202 ACTIVATION_PENDING_READBACK.", {}, 200),
            ("POST", "/financial-policies", "actor", "Author creates a draft version (validated against Payment families).", {"policy_key": S, "jurisdiction": S, "currency": S, "contract_type": S, "product": S, "version": S, "effective_from": TIME, "effective_until": TIME, "cancellation_policy_ref": S, "refund_policy_ref": S, "dispute_policy_ref": S, "adjustment_policy_ref": S, "release_conditions": {"type": "array", "items": S}, "evidence_services": {"type": "array", "items": S}, "schedules": {"type": "array", "items": S}, "requires_custody": B, "human_review": B, "partner_approval_ref": S, "component_fees": COMPONENT_FEES, "component_taxes": COMPONENT_TAXES, "owner_commission_bps": I, "commission_contract_ref": S, "withdrawal_limit_minor": I, "dual_approval_above_minor": I, "allow_self_certification": B}, 201),
            ("PUT", "/financial-policies/{id}", "actor", "Author edits a draft (expected_version required; submitted content is immutable).", {"policy_key": S, "jurisdiction": S, "currency": S, "contract_type": S, "product": S, "version": S, "effective_from": TIME, "effective_until": TIME, "cancellation_policy_ref": S, "refund_policy_ref": S, "dispute_policy_ref": S, "adjustment_policy_ref": S, "release_conditions": {"type": "array", "items": S}, "evidence_services": {"type": "array", "items": S}, "schedules": {"type": "array", "items": S}, "requires_custody": B, "human_review": B, "partner_approval_ref": S, "component_fees": COMPONENT_FEES, "component_taxes": COMPONENT_TAXES, "owner_commission_bps": I, "commission_contract_ref": S, "withdrawal_limit_minor": I, "dual_approval_above_minor": I, "allow_self_certification": B, "expected_version": I}, 200),
            ("POST", "/financial-policies/{id}/submit", "actor", "Author submits the exact draft version for approval (content frozen).", {"version": I}, 200),
            ("POST", "/financial-policies/{id}/revocation", "actor", "Author requests revocation of an ACTIVE version (Payment deactivation after approval).", {"version": I, "reason": S, "effective_at": TIME}, 200),
            ("POST", "/financial-policies/{id}/approve", "actor", "Distinct approver approves the exact version and content digest (X-MFA-Code).", {"version": I, "content_digest": S, "rationale": S}, 200),
            ("POST", "/financial-policies/{id}/reject", "actor", "Distinct approver rejects a pending version.", {"version": I, "content_digest": S, "rationale": S}, 200),
            ("POST", "/financial-policies/{id}/revocation/approve", "actor", "Distinct approver approves the revocation (X-MFA-Code); Payment records the deactivation and Admin marks REVOKED on readback (202 while pending).", {"version": I, "rationale": S}, 200),
            ("POST", "/financial-policies/{id}/revocation/reject", "actor", "Distinct approver rejects the revocation; the version stays ACTIVE.", {"version": I, "rationale": S}, 200),
        ],
        "internal": [
            ("POST", "/cases", "Open a review case by source reference. COMPANY_WORKSPACE requires business-operations-service acting for its primary representative with the signed organisation, company-workspace reference, current KYB, workspace, party, membership, evidence and version bound by a digest. The receipt is review_only. Provider alone may submit PROVIDER_ELIGIBILITY with verification references , a nonfinancial ORDER_DISPUTE bound to a paid order, line and digest, or a PROVIDER_REMEDIATION bound to a confirmed report and corrected draft for independent verification."),
            ("GET", "/vendor-artisan/holds", "Signed Provider readback of preservation holds by subject_ref."),
            ("GET", "/cases/by-source", "Authoritative case readback for the raising service (query: kind, reference). COMPANY_WORKSPACE requires the original signed Business organisation and representative and an exact company-workspace reference. Its review_only receipt grants no enforcement authority."),
            ("POST", "/cases/{id}/appeals", "Open the single appeal of an eligible decided case. COMPANY_WORKSPACE is a review-only decision."),
        ],
        "events": {
            "admin.case.updated.v1": ("review_case", {"case_id": UUID, "kind": S, "state": S, "operation": S, "version": I, "source_service": S, "source_reference": S}, ["case_id", "kind", "state"]),
            "admin.taxonomy.decision.v1": ("provider_policy", {"id":UUID,"type_id":UUID,"schema_version":I,"revision":I,"effective_at":{"type":"string","format":"date-time"},"retired":B,"digest":{"type":"string","pattern":"^[a-f0-9]{64}$"}}, ["id","type_id","schema_version","revision","effective_at","retired","digest"]),
            "admin.provider_escalation.changed.v1": ("review_case", {"case_id":UUID,"version":I,"state":{"enum":["OPEN","ACKNOWLEDGED"]}}, ["case_id","version","state"]),
            "admin.case.decided.v1": ("review_case", {"case_id": UUID, "kind": S, "outcome": S, "source_service": S, "source_reference": S, "organisation_id": UUID, "parent_case_id": UUID, "amount_minor": I, "currency": S, "execution": {"const": "PENDING_PAYMENT_SERVICE"}}, ["case_id", "kind", "outcome"]),
            "admin.restriction.updated.v1": ("restriction", {"restriction_id": UUID, "case_id": UUID, "subject_service": S, "subject_account_id": UUID, "state": S, "version": I}, ["restriction_id", "state"]),
            "admin.financial_policy.updated.v1": ("financial_policy", {"policy_version_id": UUID, "payment_policy_id": UUID, "policy_key": S, "jurisdiction": S, "currency": S, "contract_type": S, "product": S, "version_label": S, "state": S, "operation": S, "version": I, "content_digest": S, "approval_id": {"type": ["string", "null"], "format": "uuid"}, "supersedes_id": {"type": ["string", "null"], "format": "uuid"}, "superseded_by": {"type": ["string", "null"], "format": "uuid"}}, ["policy_version_id", "payment_policy_id", "policy_key", "state", "operation", "version"]),
        },
    },
}


PROFESSIONAL = {}  # (domain, method, path) -> the operation in the registry


# Admin's window on Professional Services passes bodies through, so their
# schemas are read from that service's own generated registry.
def professional_admin_routes():
    registry = {(o["method"], o["path"]): o for o in json.loads((ROOT / "contracts/registry/professional-services.json").read_text())["operations"] if o["audience"] == "internal"}
    source = (ROOT / "services/admin-service/internal/usecases/admin.go").read_text()
    out = []
    for method, path, handler in re.findall(r'r\.(Get|Post)\("/professional-services(/[^"]+)", s\.(\w+)\)', source):
        if handler == "openPayoutCase":
            out.append(("POST", "/professional-services" + path, "actor", "Reviewer opens the withdrawal approval case of a payout that the practice approved.", None, 201))
            continue
        op = registry[(method.upper(), "/professionals" + path)]
        body = op.get("request")
        note = " A fresh X-MFA-Code is required." if handler == "decideProfessionals" else ""
        PROFESSIONAL[("admin", method.upper(), "/professional-services" + path)] = op
        out.append((method.upper(), "/professional-services" + path, "actor", op["summary"] + "." + note, dict(body["properties"]) if body else None, 200))
    return out


SERVICES["admin"]["routes"] += professional_admin_routes()
# Administration of the whole platform comes from the catalogue that
# admin-service runs.
import account_recovery
import administration  # noqa: E402

ADMINISTRATION = {(m, p): schema for m, p, _, schema, _ in administration.routes()}
SERVICES["admin"]["routes"] += [(m, p, "actor", summary, dict(schema.get("properties", {})) if schema else None, status) for m, p, summary, schema, status in administration.routes()]

# Client services offer Professional Services through the shared client.
sys.path.insert(0, str(ROOT / "scripts/professional_services"))
import client_operations  # noqa: E402

def professional_client_routes(domain, public, client, pays):
    out = []
    for method, path, kind, op in client_operations.operations():
        discover = kind == "Discover"
        full = (public if discover else client) + path
        PROFESSIONAL[(domain, method, full)] = op
        body = op.get("request")
        out.append((method, full, "public" if discover else "actor", op["summary"] + ".", dict(body["properties"]) if body else None, 200))
    if pays:
        out.append(("POST", client + "/charges/{id}/pay", "actor", "Start or resume the payment of one charge you approved. Payment holds the money; repeating this returns the same checkout.", None, 200))
        out.append(("POST", client + "/charges/{id}/sync-payment", "actor", "Read the payment from Payment and pass its result to the professional's invoice.", None, 200))
    return out


SERVICES["marketplace"]["routes"] += professional_client_routes("marketplace", "/professional-services", "/professional-services/client", True)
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
            out[kind] = [(meth.upper(), path) for meth, path in re.findall(r'r\.(Get|Post|Put|Patch|Delete)\("([^"]+)"', m.group(1))]
            for prefix, discovery in re.findall(r'r\.Route\("([^"]+)", func\(r chi\.Router\) \{ s\.professionals\(\)\.Mount\(r, (true|false)\) \}\)', m.group(1)):
                out[kind] += [(meth, prefix + path) for meth, path, k, _ in client_operations.operations() if (k == "Discover") == (discovery == "true")]
                if discovery == "false":
                    out[kind] += [("POST", prefix + "/charges/{id}/pay"), ("POST", prefix + "/charges/{id}/sync-payment")]
            out[kind].sort()
    if cfg["service"] == "admin-service":
        out["Actor"] = sorted(out["Actor"] + administration.registered(ROOT / "services/admin-service/internal/usecases"))
    return out


def schema(fields):
    return {"type": "object", "additionalProperties": False, "properties": fields}


def envelope():
    return {"type": "object", "properties": {"data": {"type": "object"}}, "required": ["data"]}


def review_document_schema(op, internal=False):
    request = {"version":I, "purpose":{"type":"string","enum":["INSPECTION","CERTIFICATION","SAFETY"]}, "index":{"type":"integer","minimum":0,"maximum":19}}
    result = {**schema({"url":{"type":"string","format":"uri"},"expires_at":TIME}), "required":["url","expires_at"]}
    if internal:
        request["reviewer_id"] = UUID
        fields = {**request,"case_id":UUID,"receipt_id":UUID,"link":result}
        result = {**schema(fields),"required":list(fields)}
    else:
        op["description"] = "Requires the assigned Admin reviewer while this version is in review. The URL expires and must not be stored."
    op["requestBody"]["content"]["application/json"]["schema"] = {**schema(request),"required":["version","purpose"] + (["reviewer_id"] if internal else [])}
    op["responses"]["200"]["content"]["application/json"]["schema"]["properties"]["data"] = result


def project_photo_schema(op, internal=False):
    photo = {**schema(PROJECT_PHOTO), "required": list(PROJECT_PHOTO)}
    link = {**schema({"url": {"type": "string", "format": "uri"}, "expires_at": TIME}), "required": ["url", "expires_at"]}
    request = {**schema({"photo": photo, "grant_id": UUID, "accepted": {"type": "boolean", "description": "With grant_id only: the property source accepted these works, so their contract no longer needs to stand."}}), "required": ["photo"]} if internal else photo
    result = {**schema({"photo": photo, "link": link}), "required": ["photo", "link"]} if internal else link
    op["requestBody"]["content"]["application/json"]["schema"] = request
    op["responses"]["200"]["content"]["application/json"]["schema"]["properties"]["data"] = result


def openapi(domain, cfg):
    paths = {}
    for method, path, auth, summary, body, status in account_routes(cfg) + cfg["routes"]:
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
        if path == "/listings/{id}/reports":
            op["responses"]["200"] = {**op["responses"]["201"], "description": "The same report within 24 hours: the first one is returned"}
        if domain == "artisan" and method == "POST" and path == "/roles/applications":
            op["responses"]["200"] = {**op["responses"]["201"], "description": "Existing role application retained"}
        if domain == "artisan" and status == 204:
            op["responses"]["204"].pop("content", None)
        params = [{"name": p, "in": "path", "required": True, "schema": {"type": "string", "enum": ["VENDOR", "ARTISAN"]} if p == "role" else UUID} for p in re.findall(r"\{(\w+)\}", path)]
        source = PROFESSIONAL.get((domain, method, path))
        if source:
            params = [{**p, "schema": client_operations.SECTION if domain == "marketplace" else S} if p["name"] == "section" else p for p in params]
            params += [{"name": q["name"], "in": "query", "description": q["description"], "schema": S} for q in source.get("query", [])]
        if domain == "marketplace" and method == "GET" and path in ("/listings", "/listings/{id}"):
            params.append({"name": "source", "in": "query", "schema": {"type": "string", "enum": ["BUSINESS", "OWNER"], "default": "BUSINESS"}})
            op["description"] = ("The listing_id identifies a Business connection by default. For source=OWNER it identifies a personal listing. "
                                 "Owner discovery checks the current publication and returns a public summary with pricing_version_id, base_period, "
                                 "base_amount_minor and currency. Prices are indicative. Owner date filters, Business quotes and Business checkout "
                                 "are unavailable in personal discovery.")
            if path == "/listings":
                op["description"] += " Owner search checks up to 12 recent title matches. Business search retains its existing 200-record limit."
                params.append({"name": "q", "in": "query", "schema": {"type": "string", "maxLength": 100}})
                params.extend({"name": name, "in": "query", "description": "Business only", "schema": DATE} for name in ("date_from", "date_to"))
        if method=="GET" and path=="/commerce-checkouts/{id}/aftercare-preference":
            params.append({"name":"order_id","in":"query","required":True,"schema":UUID})
        if domain == "artisan" and method == "GET" and path in ("/vendor/customers","/artisan/customers"):
            params.append({"name":"workspace_id","in":"query","required":True,"schema":UUID})
            params.append({"name":"source","in":"query","schema":{"enum":["WALK_IN","PLATFORM","INVOICE"]}})
            params.append({"name":"before","in":"query","schema":UUID})
        if domain == "artisan" and method == "GET" and path.startswith("/vendor/suppliers"):
            params.append({"name":"before","in":"query","schema":UUID})
        if domain == "artisan" and path.startswith("/vendor/procurement/") and method == "GET":
            params.append({"name":"before","in":"query","schema":UUID,"description":"Use next_before from the preceding page."})
        if method=="GET" and path in ("/custom-orders","/vendor/custom-orders","/communications/contexts","/vendor-artisan/communications/contexts"):
            params.append({"name":"before","in":"query","schema":UUID,"description":"Use next_before from the preceding page."})
        if method=="GET" and path in ("/conflicts/declarations","/employees/custody","/employees/handovers","/vendor/inventory/alerts","/vendor/inventory/conditions","/vendor/inventory/counting-lots","/vendor/inventory/counts","/vendor/inventory/counterchecks","/vendor/warehouses/{id}/bins","/risk/alerts","/privacy/handovers","/reviews","/vendor-artisan/roles/{id}/oversight","/complaints","/insurance/policies","/rentals","/equipment","/vendor/rentals","/vendor/equipment"):
            params.append({"name":"before","in":"query","schema":UUID,"description":"Use next_before from the previous page."})
        if domain == "artisan" and path == "/memberships/{id}":
            params.append({"name": "view", "in": "query", "required": True, "schema": {"enum": ["VENDOR", "ARTISAN", "ALL"]}})
        if path=="/services/{id}/price-preview":
            params.extend({"name":key,"in":"query","required":key in ("service_version","region"),"schema":value} for key,value in (("service_version",I),("region",S),("property_type",S),("unit",S),("quantity",{"type":"string","pattern":"^[0-9]{1,7}([.][0-9]{1,3})?$"}),("lat_e1",{"type":"integer","minimum":-900,"maximum":900}),("lon_e1",{"type":"integer","minimum":-1800,"maximum":1800})))
        if path=="/resident-visits/{id}":
            params.append({"name":"relationship","in":"query","required":True,"schema":{"type":"string","enum":["TENANT","GUEST"]}})
            if method=="GET": params.append({"name":"before","in":"query","schema":UUID})
        if path=="/privacy/requests/{id}/records":
            params.append({"name":"source","in":"query","required":True,"schema":{"enum":["BUSINESS_WORK","OWNER_WORK","OWNER_QUOTES","MEMBERSHIPS","TIMESHEETS","ATTENDANCE","POLICIES","WORKSPACES","REQUESTS"]}})
            params.append({"name":"before","in":"query","schema":UUID})
        if path=="/privacy/requests/{id}/document":
            params.append({"name":"policy_id","in":"query","required":True,"schema":UUID})
        if domain=="artisan" and path=="/notifications/status":
            params.append({"name":"scope","in":"query","schema":{"type":"string","enum":["activity","requests"]}})
        if domain=="admin" and path=="/vendor-artisan/queue-report":
            params.extend({"name":k,"in":"query","required":True,"schema":TIME} for k in ("from","until"))
        if domain=="admin" and path=="/vendor-artisan/escalations":
            params.append({"name":"before","in":"query","schema":UUID})
        if domain=="admin" and path=="/vendor-artisan/triage":
            params.append({"name":"queue","in":"query","required":True,"schema":{"type":"string","enum":["categories","companies","products","services","inspections","deliveries","returns","workmanship","emergencies","rentals","fraud","reviews","privacy","insurance","incidents","mixed"]}})
        if domain=="admin" and path in ("/vendor-artisan/triage","/vendor-artisan/accounts","/vendor-artisan/privacy","/vendor-artisan/roles","/vendor-artisan/categories","/vendor-artisan/listings","/vendor-artisan/complaints","/vendor-artisan/recalls","/vendor-artisan/appeals"):
            params.extend({"name":name,"in":"query","schema":UUID if name=="before" else S} for name in ("before","state","role","reason","source_kind","category_key"))
        if path in ("/vendor-artisan/project-supply/contracts/{id}/completion","/vendor-artisan/project-supply/contracts/{id}/progress"):
            params.append({"name":"digest","in":"query","required":True,"schema":S})
        if path in ("/project-contracts","/contractor-engagements","/inspection-requests","/project-contracts/{id}/defects") and method == "GET":
            params.append({"name":"before","in":"query","schema":UUID})
        if path == "/vendor/pos/registers/{id}/stock":
            params.extend({"name":key,"in":"query","schema":S,"description":"Supply exactly one of sku or gtin."} for key in ("sku","gtin"))
        if domain == "artisan" and path in ("/finance/delivery-payments","/workspaces/{id}/inventory-valuations","/vendor/inventory/valuations/{id}/lines","/workspaces/{id}/branches","/workspaces/{id}/departments","/workspaces/{id}/teams","/workspaces/{id}/employees","/memberships", "/artisan/workforce/alerts", "/vendor/project-supply", "/vendor/coupons", "/vendor/promotions", "/workspaces/{id}/memberships", "/artisan/timesheets", "/vendor/pos/registers", "/vendor/pos/registers/{id}/stock", "/vendor/pos/shifts/{id}/receipts"):
            params.append({"name": "before", "in": "query", "schema": UUID, "description": "Use next_before from the preceding page of up to 50 records."})
        if domain == "artisan" and method == "GET" and path == "/workspaces/{id}/verification-cases":
            params.append({"name": "role", "in": "query", "schema": {"type": "string", "enum": ["VENDOR", "ARTISAN"]}})
        if domain == "artisan" and method == "GET" and path in ("/artisan/manpower/offers","/artisan/workforce/availability","/artisan/workforce/alerts"):
            fields = {"workspace_id":UUID}
            if path == "/artisan/workforce/availability":
                fields.update({"from":TIME, "until":TIME, "category_key":S, "region":S})
            params.extend({"name":k,"in":"query","required":True,"schema":v} for k,v in fields.items())
        if domain == "artisan" and method == "GET" and path == "/artisan/calendar":
            for key, shape in {"workspace_id":UUID, "from":TIME, "until":TIME, "transfer_minutes":{"type":"integer","minimum":0,"maximum":180}}.items():
                params.append({"name":key,"in":"query","required":key!="transfer_minutes","schema":shape})
        if domain == "artisan" and method == "GET" and path == "/artisan/emergency/availability":
            params.append({"name": "service_id", "in": "query", "required": True, "schema": UUID})
        if domain=="artisan" and method=="GET" and path=="/artisan/job-requests":
            for key, shape in {"service_id":UUID,"region":S,"property_type":S,"urgent":B,"min_budget_minor":I,"max_budget_minor":I,"deadline_before":TIME}.items():
                params.append({"name":key,"in":"query","required":False,"schema":shape})
        if domain == "artisan" and method == "GET" and path in ("/artisan/job-requests", "/artisan/slots", "/artisan/bookings", "/artisan/services", "/vendor/goods-schedules", "/vendor/warranties", "/vendor/product-revisions", "/vendor/products", "/vendor/inventory", "/vendor/inventory/replenishment", "/vendor/warehouses", "/vendor/orders", "/vendor/pickup-windows", "/vendor/transfers", "/capabilities"):
            params.append({"name": "workspace_id", "in": "query", "required": True, "schema": UUID})
        if domain=="artisan" and path in ("/dashboard","/combined/alerts","/vendor/analytics","/artisan/analytics","/combined/analytics"):
            params.append({"name":"workspace_id","in":"query","required":True,"schema":UUID})
            params.extend({"name":name,"in":"query","schema":shape} for name,shape in (("from",TIME),("until",TIME),("currency",{"const":"NGN"}),("category_key",S),("warehouse_id",UUID)))
            if path=="/dashboard":
                params.append({"name":"view","in":"query","schema":{"enum":["VENDOR","ARTISAN","ALL"]}})
        if path=="/combined/packages" and method=="GET":
            params.append({"name":"before","in":"query","schema":UUID})
            if domain=="artisan":
                params.append({"name":"workspace_id","in":"query","schema":UUID,"required":True})
        if domain=="marketplace" and path in ("/combined/holds","/combined/confirm","/combined/cancel"):
            params.append({"name":"checkout_id","in":"query","required":True,"schema":UUID})
        if domain=="artisan" and method=="GET" and path in ("/finance/invoices","/finance/expenses","/finance/earnings","/finance/statements","/finance/reconciliation"):
            params.extend([{"name":"workspace_id","in":"query","required":True,"schema":UUID},{"name":"role","in":"query","schema":{"enum":["VENDOR","ARTISAN"]}},{"name":"warehouse_id","in":"query","schema":UUID}])
            if path in ("/finance/invoices","/finance/expenses","/finance/reconciliation"):
                params.append({"name":"before","in":"query","schema":UUID})
        if domain == "artisan" and path in ("/finance/wallet-readback","/finance/payment-outcomes"):
            params.extend({"name":name,"in":"query","required":True,"schema":UUID} for name in ("workspace_id","authority_id"))
        if domain == "artisan" and path == "/finance/fee-preview":
            params.append({"name": "preview_id", "in": "query", "required": True, "schema": UUID})
            params.append({"name": "kind", "in": "query", "schema":{"type":"string","enum":["VENDOR_GOODS","VENDOR_WHOLESALE","ARTISAN_SERVICE","ARTISAN_RECURRING","ARTISAN_MANPOWER","ARTISAN_TRADE"],"default":"VENDOR_GOODS"}})
        if domain == "artisan" and path == "/vendor/price-books":
            params.append({"name": "product_id", "in": "query", "required": True, "schema": UUID})
        if domain == "artisan" and method == "GET" and path.startswith("/categories"):
            params.append({"name": "role", "in": "query", "schema": {"type": "string", "enum": ["VENDOR", "ARTISAN"]}})
            if path == "/categories" or path.endswith("/children"):
                params.append({"name":"locale","in":"query","schema":S})
            if path == "/categories":
                params.extend([{"name": "parent_id", "in": "query", "schema": UUID}, {"name": "q", "in": "query", "schema": S}, {"name": "category_key", "in": "query", "schema": S}])
            if path.endswith("/schema"):
                params.append({"name": "version", "in": "query", "schema": I})
        if method != "GET":
            keys_optional = (*RECOVERY,*(o.split()[1] for o in account_links.UNKEYED),"/auth/step-up","/auth/step-up/challenge","/vendor-artisan/listings/{id}/document","/project-supply/evidence","/auth/email-change","/auth/email-change/verify","/auth/recovery","/auth/recovery/verify","/auth/register","/auth/login","/auth/contact","/auth/contact/verify", "/auth/refresh", "/auth/logout", "/auth/logout-all", "/auth/otp/request", "/auth/otp/verify", "/auth/step-up/request", "/auth/step-up/verify", "/listings/{id}/views", "/mfa/enrol", "/mfa/confirm", "/workspaces/{id}/verification-uploads/{media_id}/complete")
            params.append({"name": "Idempotency-Key", "in": "header", "required": method in ("POST", "PUT", "PATCH") and path not in keys_optional, "schema": S})
        if domain == "artisan" and path=="/vendor/product-revisions":
            params.append({"name":"cursor","in":"query","schema":UUID})
        if domain == "artisan" and path in ("/vendor/shipments", "/vendor/returns"):
            allowed=["PICKED","PACKED","READY","ACCEPTED","DAMAGED","SHORTAGE","CANCELLED"] if path.endswith("shipments") else ["REQUESTED","AUTHORIZED","RECEIVED","INSPECTED","DECLINED","PENDING_PAYMENT","REFUNDED","FAILED","REPLACED"]
            for name in ("workspace_id","warehouse_id","order_id","state","before"):
                params.append({"name":name,"in":"query","required":name=="workspace_id","schema":{"type":"string","enum":allowed} if name=="state" else UUID})
        if path in ("/catalogue/services", "/vendor-artisan/services", "/catalogue/products", "/vendor-artisan/products"):
            params.append({"name":"attribute_filter","in":"query","required":False,"schema":{"type":"string","maxLength":2048},"description":"URL-encoded JSON object with up to eight typed filter_fields from the chosen service_type_id or category_type_id. All predicates must match the same service or SKU."})
        if path in ("/catalogue/services", "/vendor-artisan/services"):
            for name in ("q","region","category_key","service_type_id","collection","mode","available","min_price_minor","max_price_minor","min_rating","min_capacity","skill","cursor","limit","property_type","ranked","preferred_service_id","exclude_service_id","lat_e1","lon_e1","starts_after","starts_before"):
                filter_schema={"min_price_minor":{"type":"integer","minimum":1},"max_price_minor":{"type":"integer","minimum":1},"min_rating":{"type":"integer","minimum":1,"maximum":5},"min_capacity":{"type":"integer","minimum":1,"maximum":1000},"limit":{"type":"integer","minimum":1,"maximum":50},"available":B,"service_type_id":UUID,"cursor":UUID,"ranked":B,"preferred_service_id":UUID,"exclude_service_id":UUID,"starts_after":TIME,"starts_before":TIME,**DISPATCH_AREA["properties"]}.get(name,S)
                params.append({"name":name,"in":"query","required":False,"schema":filter_schema})
        if domain != "admin" and path in ("/catalogue/categories","/vendor-artisan/categories"):
            for name in ("role","q","category_key","parent_id","locale"):
                params.append({"name":name,"in":"query","required":False,"schema":{"role":{"type":"string","enum":["VENDOR","ARTISAN"]},"parent_id":UUID}.get(name,S)})
        if path in ("/catalogue/rentals","/vendor-artisan/rental-catalogue"):
            for name in ("q","region","category_key","category_type_id","collection","min_price_minor","max_price_minor","starts_at","rate_unit","units","site_delivery","operator_required","cursor","limit"):
                filter_schema={"min_price_minor":{"type":"integer","minimum":1},"max_price_minor":{"type":"integer","minimum":1},"units":{"type":"integer","minimum":1,"maximum":8784},"rate_unit":{"type":"string","enum":["HOUR","DAY","WEEK","MONTH"]},"starts_at":{"type":"string","format":"date-time"},"limit":{"type":"integer","minimum":1,"maximum":50},"cursor":UUID,"category_type_id":UUID,"site_delivery":B,"operator_required":B}.get(name,S)
                params.append({"name":name,"in":"query","required":False,"schema":filter_schema})
        if path in ("/catalogue/products", "/vendor-artisan/products"):
            for name in ("q","region","brand","condition","category_key","category_type_id","collection","mode","in_stock","min_price_minor","max_price_minor","min_rating","cursor","limit"):
                filter_schema = {"min_price_minor":{"type":"integer","minimum":1},"max_price_minor":{"type":"integer","minimum":1},"min_rating":{"type":"integer","minimum":1,"maximum":5},"min_capacity":{"type":"integer","minimum":1,"maximum":1000},"limit": {"type":"integer","minimum":1,"maximum":50}, "cursor":UUID, "in_stock":B, "category_type_id":UUID}.get(name,S)
                params.append({"name": name, "in": "query", "required": False, "schema": filter_schema})
        link = LINKS.get((method, path)) if cfg["service"] != "admin-service" else None
        if link:
            params += account_links.parameters(link)
            op["responses"][str(status)]["content"]["application/json"]["schema"]["properties"]["data"] = link[5]
        if "X-MFA-Code" in summary:
            params.append({"name": "X-MFA-Code", "in": "header", "required": True, "schema": S})
        if params:
            op["parameters"] = params
        if body:
            op["requestBody"] = {"required": True, "content": {"application/json": {"schema": schema(body)}}}
            if path in ("/auth/login", "/auth/contact"):
                op["requestBody"]["content"]["application/json"]["schema"].update(oneOf=[{"required": ["email"]}, {"required": ["phone"]}])
            if path == "/auth/register":
                op["requestBody"]["content"]["application/json"]["schema"]["required"] = list(body)
            if link:
                op["requestBody"]["content"]["application/json"]["schema"] = link[4]
            if path in RECOVERY:
                op["requestBody"]["content"]["application/json"]["schema"] = RECOVERY[path][3]
            if source and source["request"].get("required"):
                op["requestBody"]["content"]["application/json"]["schema"]["required"] = source["request"]["required"]
            if domain == "artisan" and path in ("/artisan/jobs/{id}/assign-crew", "/artisan/jobs/{id}/replace-worker", "/artisan/jobs/{id}/timesheets", "/artisan/manpower/requests/{id}/accept", "/vendor/promotions", "/artisan/assignments/{id}/timesheets", "/artisan/timesheets/{id}/review", "/memberships/{id}/qualifications", "/memberships/{id}/shifts", "/artisan/bookings/{id}/assign-crew", "/artisan/assignments/{id}/arrive", "/artisan/assignments/{id}/depart", "/workspaces/{id}/invitations", "/invitations/{id}/accept", "/invitations/{id}/decline", "/memberships/{id}/revoke"):
                op["requestBody"]["content"]["application/json"]["schema"]["required"] = [k for k in body if k != "warehouse_id"]
            if path == "/service-requests/safety-check":
                op["requestBody"]["content"]["application/json"]["schema"]["required"] = ["incident"]
            if path in ("/insurance/claims/{id}/work-response","/artisan/calendar/route-suggestions"):
                op["requestBody"]["content"]["application/json"]["schema"]["required"] = list(body)
            if domain == "artisan" and path == "/categories/{id}/validate":
                op["requestBody"]["content"]["application/json"]["schema"]["required"] = ["role","schema_version","attributes"]
            if domain == "artisan" and path == "/artisan/emergency/availability":
                op["requestBody"]["content"]["application/json"]["schema"].update(required=["service_id","service_version","expected_version","state"], **{"if":{"properties":{"state":{"const":"AVAILABLE"}}},"then":{"required":["regions","starts_at","ends_at"],"properties":{"regions":{"minItems":1}}},"else":{"properties":{"regions":{"maxItems":0}},"not":{"anyOf":[{"required":["starts_at"]},{"required":["ends_at"]},{"required":["centre"]},{"required":["radius_km"]}]}},"allOf":[{"if":{"required":["centre"]},"then":{"required":["radius_km"]}},{"if":{"required":["radius_km"]},"then":{"required":["centre"]}}]})
            if domain == "artisan" and path == "/workspaces/{id}/invitations":
                op["requestBody"]["content"]["application/json"]["schema"].update(required=["email"],oneOf=[{"required":["template_id"],"not":{"required":["warehouse_id"]}},{"required":["permissions"]}])
            if domain == "artisan" and method == "POST" and path == "/workspaces/{id}/approval-rules":
                op["requestBody"]["content"]["application/json"]["schema"].update(required=["warehouse_id","action","reason","expected_version"], **{"if":{"properties":{"action":{"const":"REQUIRE"}}},"then":{"required":["membership_id"]},"else":{"not":{"required":["membership_id"]}}})
            if domain == "artisan" and method == "POST" and path in ("/vendor/inventory/counterchecks","/employees/{id}/custody","/custody/{id}/recover","/employees/{id}/handover"):
                op["requestBody"]["content"]["application/json"]["schema"]["required"] = list(body)
            if domain == "artisan" and method == "POST" and path == "/workspaces/{id}/staff-roles":
                op["requestBody"]["content"]["application/json"]["schema"]["required"] = ["label","permissions"]
            if domain == "artisan" and path.startswith(("/vendor/customers","/artisan/customers","/vendor/suppliers")):
                op["requestBody"]["content"]["application/json"]["schema"]["required"] = [k for k in body if k != "resolve_id"]
            if domain == "artisan" and path.startswith("/vendor/procurement/"):
                op["requestBody"]["content"]["application/json"]["schema"]["required"] = [k for k in body if k not in ("invite","rejected")]
            if path in ("/analytics/recommendations","/reports/exports","/dashboard/preferences"):
                op["requestBody"]["content"]["application/json"]["schema"]["required"] = list(body) if path=="/dashboard/preferences" else ["workspace_id"]
            if path.startswith("/combined/"):
                op["requestBody"]["content"]["application/json"]["schema"]["required"] = [k for k in body if k != "previous_id"]
            if path.startswith(("/finance/invoices","/finance/expenses","/finance/payout-requests","/finance/statement-exports")):
                op["requestBody"]["content"]["application/json"]["schema"]["required"] = [k for k in body if k not in ("warehouse_id","invoice_id")]
            if path=="/combined/packages" and method=="POST":
                op["requestBody"]["content"]["application/json"]["schema"].update(required=["workspace_id","name","cancellation_terms","goods","service_id","service_version"], **{"if":{"required":["installer_workspace_id"]},"then":{"required":["installation_terms"]},"else":{"not":{"required":["installation_terms"]}}})
                op["requestBody"]["content"]["application/json"]["schema"]["not"]={"required":["maintenance","equipment_id"],"properties":{"maintenance":{"const":True}}}
            if path in ("/combined/packages/{id}/partnership","/combined/transactions/{id}/installation-earnings"):
                op["requestBody"]["content"]["application/json"]["schema"]["required"]=list(body)
            if path in ("/combined/transactions/{id}/release","/combined/transactions/{id}/installation-review","/service-bookings/{id}/payment/schedule","/service-period-payments/{id}/cancel"):
                op["requestBody"]["content"]["application/json"]["schema"]["required"] = [k for k in body if k != "pool_id"]
            if path.startswith(("/custom-orders","/vendor/custom-orders","/vendor/production-orders")):
                op["requestBody"]["content"]["application/json"]["schema"]["required"] = [k for k in body if k != "serial"]
            if path.startswith(("/privacy/","/vendor-artisan/privacy/","/vendor-artisan/holds/")) or path in ("/workspaces/{id}/closure-requests","/roles/{id}/withdraw"):
                op["requestBody"]["content"]["application/json"]["schema"]["required"] = [k for k in body if k not in ("assistant_id","assisted_until","display_name","terms_digest") and (k!="detail" or path!="/roles/{id}/withdraw")]
            if path in ("/service-requests/{id}/clarify","/artisan/job-requests/{id}/clarify","/artisan/job-requests/{id}/interest","/artisan/job-requests/{id}/accept-invitation"):
                op["requestBody"]["content"]["application/json"]["schema"]["required"] = [k for k in body if k != "question_id"]
            if path.startswith("/artisan/jobs/{id}/offline-"):
                op["requestBody"]["content"]["application/json"]["schema"]["required"] = [k for k in body if k != "media_id"]
            if path.startswith("/insurance/") or path in ("/incidents","/complaints","/artisan/jobs/{id}/incidents"):
                op["requestBody"]["content"]["application/json"]["schema"]["required"] = [k for k in body if k != "membership_id" and (k!="evidence_media_ids" or path.endswith(("/incidents","/evidence")))]
            if path in ("/reviews","/reviews/{id}/challenge","/risk/report","/vendor/reviews/{id}/respond","/artisan/reviews/{id}/respond"):
                op["requestBody"]["content"]["application/json"]["schema"]["required"] = [k for k in body if k != "evidence_media_ids"]
            if path.startswith(("/rentals/", "/vendor/rentals/", "/vendor/equipment")):
                op["requestBody"]["content"]["application/json"]["schema"]["required"] = [k for k in body if k not in ("operator_booking_id","site_delivery_terms","destination_ref","package_id","package_version") or path=="/rentals/{id}/receive"]
            if path=="/service-contracts/{id}/accept":
                op["requestBody"]["content"]["application/json"]["schema"]["required"]=["version","digest","contract_quote_digest"]
            if path=="/rentals/quote":
                op["requestBody"]["content"]["application/json"]["schema"]["dependentRequired"]={"package_id":["operator_booking_id","package_version"],"package_version":["package_id"]}
            if path == "/commerce-checkouts/{id}/order-disputes":
                op["requestBody"]["content"]["application/json"]["schema"].update(required=["order_id","line_id","order_version","action","detail"], **{"if":{"properties":{"action":{"const":"OPEN"}}},"then":{"required":["reason"],"not":{"anyOf":[{"required":["dispute_id"]},{"required":["dispute_version"]}]}},"else":{"required":["dispute_id","dispute_version"],"not":{"anyOf":[{"required":["reason"]},{"required":["evidence_media_ids"]}]}}})
            if path == "/vendor/warranties/{id}/extensions":
                op["requestBody"]["content"]["application/json"]["schema"].update(required=["version","scope","days"], **{"if":{"properties":{"scope":{"const":"SUPPLIER"}}},"then":{"required":["receipt_id"]},"else":{"not":{"required":["receipt_id"]}}})
            if path in ("/vendor/warranty-extensions/{id}/respond","/commerce-checkouts/{id}/warranty-extensions","/vendor/orders/{id}/notes","/commerce-checkouts/{id}/warranty-handover","/commerce-checkouts/{id}/line-cancellations","/vendor/orders/{id}/line-cancellations"):
                op["requestBody"]["content"]["application/json"]["schema"]["required"] = list(body)
            if path == "/goods-schedules/{id}/actions":
                op["requestBody"]["content"]["application/json"]["schema"].update(required=["action"], allOf=[
                    {"if":{"properties":{"action":{"enum":["ACCEPT","RELEASE"]}}},"then":{"required":["terms_digest"]}},
                    {"if":{"properties":{"action":{"const":"RELEASE"}}},"then":{"required":["occurrence"]},"else":{"not":{"required":["occurrence"]}}}])
            if path in ("/goods-schedules","/vendor/goods-schedules/{id}/offer","/commerce-checkouts/{id}/warranty-invitations","/product-warranties/{id}/visits","/product-warranties/{id}/handover","/product-warranties/{id}/transfer"):
                op["requestBody"]["content"]["application/json"]["schema"]["required"] = list(body)
            if path == "/vendor/claims/{id}/visits":
                op["requestBody"]["content"]["application/json"]["schema"].update(required=["action","claim_version"], allOf=[
                    {"if":{"properties":{"action":{"const":"OFFER"}}},"then":{"required":["starts_at","ends_at"]},"else":{"required":["visit_id"]}},
                    {"if":{"properties":{"action":{"const":"COMPLETE"}}},"then":{"required":["proof_ref"]}}])
            if path == "/product-warranties/{id}/claims":
                op["requestBody"]["content"]["application/json"]["schema"].update(required=["invitation_id","warranty_id","action","detail"], **{"if":{"properties":{"action":{"const":"submit"}}},"then":{"required":["batch"]},"else":{"required":["claim_id","version"]}})
            if path == "/commerce-checkouts/{id}/claims":
                op["requestBody"]["content"]["application/json"]["schema"].update(required=["warranty_id","action","detail"], allOf=[
                    {"if":{"properties":{"action":{"enum":["appeal","accept"]}}},"then":{"required":["claim_id","version"]}},
                    {"if":{"required":["coverage_type"],"properties":{"coverage_type":{"const":"WORKMANSHIP"}}},
                     "then":{"not":{"anyOf":[{"required":["batch"]},{"required":["serial"]},{"required":["evidence_media_ids"]}]}},
                     "else":{"if":{"properties":{"action":{"const":"submit"}}},"then":{"required":["batch"]}}}])
            if path == "/service-bookings/{id}/claims":
                op["requestBody"]["content"]["application/json"]["schema"].update(required=["warranty_id","action","detail"], **{"if":{"properties":{"action":{"enum":["appeal","accept"]}}},"then":{"required":["claim_id","version"]}})
            if path=="/artisan/jobs/{id}/progress":
                op["requestBody"]["content"]["application/json"]["schema"]["required"]=list(body)
            if path=="/service-bookings/{id}/evidence" or "/visit/" in path or path.startswith("/artisan/claims/") or path in ("/artisan/manpower/offers", "/artisan/manpower/requests/{id}/quote", "/service-requests", "/service-requests/{id}/accept", "/service-requests/{id}/cancel", "/artisan/job-requests/{id}/assess", "/artisan/job-requests/{id}/decline", "/artisan/job-requests/{id}/withdraw", "/artisan/job-requests/{id}/quotes", "/artisan/services/{id}/slots", "/service-bookings/hold", "/service-bookings/{id}/accept", "/service-bookings/{id}/cancel", "/artisan/services", "/artisan/services/{id}", "/artisan/services/{id}/publish", "/artisan/services/{id}/pause", "/artisan/services/{id}/submit", "/vendor/returns/{id}/replace", "/commerce-checkouts/{id}/replacements", "/vendor/products/{id}/recall", "/vendor/claims/{id}/inspect", "/vendor/claims/{id}/reject", "/vendor/claims/{id}/resolve", "/commerce-checkouts/{id}/release", "/vendor/returns/{id}/request-refund", "/commerce-checkouts/{id}/returns", "/vendor/returns/{id}/authorize", "/vendor/returns/{id}/receive", "/vendor/returns/{id}/inspect", "/commerce-checkouts/{id}/inspection", "/vendor/orders/{id}/shipments", "/vendor/shipments/{id}/cancel", "/vendor/shipments/{id}/pack", "/vendor/pickups/{id}/handover", "/vendor/shipments/{id}/record-proof", "/commerce-checkouts/{id}/pay", "/vendor/orders/{id}/earnings", "/vendor/orders/{id}/confirm", "/vendor/orders/{id}/cancel", "/commerce-checkouts/{id}/prepare-payment", "/commerce-checkouts/{id}/orders", "/commerce-checkouts/{id}/accept", "/commerce-checkouts/{id}/hold", "/commerce-checkouts/{id}/pickup", "/vendor/pickup-windows"):
                op["requestBody"]["content"]["application/json"]["schema"]["required"] = [k for k in body if k not in ("shift_roster","safety_document_refs","budget_minor","repeat","urgent","shift_ids","follow_up_booking_id","serial","triage","alternatives","add_ons","work")]
        if path in ("/commerce-checkouts/{id}/returns","/vendor/returns/{id}/receive","/vendor/returns/{id}/authorize","/vendor/returns/{id}/supplier-claim","/vendor/supplier-claims/{id}/respond") and body:
            op["requestBody"]["content"]["application/json"]["schema"]["required"] = [k for k in body if k not in ("collection","serial","collection_action","collection_code","collection_proof_ref")]
        if path=="/commerce-checkouts/{id}/pickup" and body:
            op["requestBody"]["content"]["application/json"]["schema"]["required"] = ["version","quote_digest","window_ids"]
        if path=="/commerce-checkouts/{id}/accept" and body:
            s = op["requestBody"]["content"]["application/json"]["schema"]
            s["required"] = ["version","digest"]
            s["oneOf"] = [{"required":[k],"properties":{k:{"const":True},other:{"const":False}}} for k,other in (("collect_in_person","accept_delivery"),("accept_delivery","collect_in_person"))]
        if path=="/vendor/products/{id}/prices" and body:
            op["requestBody"]["content"]["application/json"]["schema"]["required"] = ["sku_id","product_version","expected_version","mode","tiers"]
        if path=="/vendor/transfers" and body:
            op["requestBody"]["content"]["application/json"]["schema"]["required"] = ["lot_id","destination_id","qty","unit"]
        if path in ("/vendor/inventory/receive","/vendor/receipts") and body:
            op["requestBody"]["content"]["application/json"]["schema"]["required"] = ["warehouse_id","sku_id","qty","unit","batch","owner_ref"]
        if (path.startswith("/vendor/warehouses/{id}") or path in ("/vendor/transfers/{id}/resolve","/vendor/inventory/counts","/vendor/inventory/adjust")) and body:
            op["requestBody"]["content"]["application/json"]["schema"]["required"] = list(body)
        if path in ("/commerce-checkouts/{id}/delegate", "/commerce-checkouts/{id}/revoke-delegate", "/pickup-permits/{id}/inspection", "/vendor-artisan/reconciliation/{id}/propose", "/vendor-artisan/commands/{id}/decide", "/vendor-artisan/escalations/{id}/acknowledge") and body:
            op["requestBody"]["content"]["application/json"]["schema"]["required"] = list(body)
        if path == "/commerce-checkouts/{id}/delivery" and body:
            op["requestBody"]["content"]["application/json"]["schema"]["required"] = ["shipment_id","destination_ref","region","mode"]
        if path in ("/commerce-checkouts/{id}/inspection","/pickup-permits/{id}/inspection") and body:
            pair=["photo_media_id","signature_media_id","confirm_signature"]
            op["requestBody"]["content"]["application/json"]["schema"].update(required=["shipment_id","code","outcome"],dependentRequired={k:[i for i in pair if i!=k] for k in pair})
        if path.startswith("/storefronts") and body:
            op["requestBody"]["content"]["application/json"]["schema"]["required"] = list(body)
        if path in ("/catalogue/products/{id}/image","/vendor-artisan/products/{id}/image"):
            for name,limits in (("position",{"minimum":1,"maximum":20}),("version",{"minimum":1})):
                op.setdefault("parameters",[]).append({"name":name,"in":"query","required":True,"schema":{"type":"integer",**limits}})
        if path in ("/catalogue/storefronts/{id}/image","/vendor-artisan/storefronts/{id}/image"):
            for name,limits in (("position",{"minimum":0,"maximum":12}),("version",{"minimum":1})):
                op.setdefault("parameters",[]).append({"name":name,"in":"query","required":True,"schema":{"type":"integer",**limits}})
        if path in ("/catalogue/storefronts","/vendor-artisan/storefronts"):
            for name in ("q","role","region","category_key","category_type_id","collection","min_rating","min_capacity","cursor","limit"):
                filter_schema={"min_rating":{"type":"integer","minimum":1,"maximum":5},"min_capacity":{"type":"integer","minimum":1,"maximum":1000},"limit":{"type":"integer","minimum":1,"maximum":50},"cursor":UUID,"category_type_id":UUID}.get(name,S)
                op.setdefault("parameters",[]).append({"name":name,"in":"query","required":False,"schema":filter_schema})
        if path.startswith(("/project-contracts","/project-supply","/vendor/project-supply","/construction-tenders","/contractor-companies")) and body:
            op["requestBody"]["content"]["application/json"]["schema"]["required"] = [key for key in body if key != "variation"]
        if path.startswith("/vendor/pos/") and body:
            op["requestBody"]["content"]["application/json"]["schema"]["required"] = [k for k in body if k not in ("discount_minor","included_tax_minor","tax_basis")]
            if path in ("/vendor/pos/sales/{id}/void","/vendor/pos/sales/{id}/return"):
                op["responses"]["202"]={"description":"Electronic refund pending approval and verified Payment confirmation. Stock remains sold."}
            if path=="/vendor/pos/electronic":
                op["responses"]["200"]={"description":"Previously reserved electronic basket."}
            if path in ("/vendor/pos/sync","/vendor/pos/sales"):
                op["responses"]["200"] = {"description":"Receipt already recorded."}
            if path == "/vendor/pos/sync":
                op["responses"]["202"] = {"description":"Supervisor review required. No stock has been deducted."}
        if path == "/project-supply/{id}/payments":
            result = {"source_domain":{"type":"string","enum":["individual-owner","business-operations","marketplace"]},"sponsor_id":UUID,"grant_id":UUID,"charge_id":UUID,"digest":{"type":"string","pattern":"^[a-f0-9]{64}$"},"phase":{"type":"string","enum":["INSTALLMENT","MILESTONE","FINAL"]},"amount_minor":I,"net_minor":I,"currency":S,"expires_at":TIME,"state":{"type":"string","enum":["AWAITING_YOU","CONFIRMED"]}}
            row = {**schema(result), "required":list(result)}
            op["responses"]["200"]["content"]["application/json"]["schema"]["properties"]["data"] = {**schema({"items":{"type":"array","items":row}}), "required":["items"]}
        if path == "/project-supply/{id}/earnings":
            op["requestBody"]["content"]["application/json"]["schema"]["required"] = list(body)
            result = {"authority_id":UUID,"digest":S,"earnings_ready":{"type":"boolean","enum":[True]}}
            op["responses"]["200"]["content"]["application/json"]["schema"]["properties"]["data"] = {**schema(result), "required":list(result)}
        if path in ("/project-supply/{id}/match-invoice", "/vendor/project-supply/{id}/invoices"):
            op["requestBody"]["content"]["application/json"]["schema"]["required"] = list(body)
        if path=="/commerce-checkouts/{id}/aftercare-preference" and method=="POST":
            op["requestBody"]["content"]["application/json"]["schema"]["required"] = ["order_id","version","decision"]
        if path == "/project-supply/evidence":
            project_photo_schema(op)
        if path == "/vendor-artisan/listings/{id}/document":
            review_document_schema(op)
        if domain == "admin" and (method, path) in ADMINISTRATION:
            administration.shape(op, path, ADMINISTRATION[(method, path)])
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
            params.append({"name": "Idempotency-Key", "in": "header", "required": path not in ("/vendor-artisan/project-supply/evidence","/vendor-artisan/project-supply/contracts/{id}/payables","/vendor-artisan/admin/listings/{id}/document"), "schema": S})
            op["requestBody"] = {"required": True, "content": {"application/json": {"schema": {"type": "object"}}}}
        if path == "/vendor-artisan/project-supply/contracts/{id}/payables":
            digest = {"type":"string","pattern":"^[a-f0-9]{64}$"}
            schedule = {"type":"object","required":["grant","boq_version","lines","digest"],
                        "properties":{"grant":{"type":"object"},"boq_version":I,"lines":{"type":"array","items":{"type":"object"},"minItems":1,"maxItems":100},"digest":digest}}
            receipt = {**schema({"handover":{"type":"object"},"acceptance_id":UUID,"accepted_at":TIME}), "required":["handover","acceptance_id","accepted_at"]}
            fields = {"sponsor_id":UUID,"schedule":schedule,"receipt":receipt}
            op["requestBody"]["content"]["application/json"]["schema"] = {**schema(fields),"required":["sponsor_id","schedule"]}
            result = {"kind":{"type":"string","enum":["MATERIAL","TRADE"]},"line_id":UUID,"request_id":UUID,"reference_id":UUID,
                      "invoice_id":UUID,"payee_workspace_id":UUID,"payee_account_id":UUID,"category_key":S,"amount_minor":I,"currency":S,"evidence_digest":digest,"receipt_digest":digest}
            item = {**schema(result),"required":[key for key in result if key not in ("invoice_id","receipt_digest")]}
            op["responses"]["200"]["content"]["application/json"]["schema"]["properties"]["data"] = {**schema({"items":{"type":"array","items":item}}),"required":["items"]}
        if path == "/vendor-artisan/project-supply/seal":
            fields = {"contract_id":UUID,"boq_version":I,"digest":S}
            op["requestBody"]["content"]["application/json"]["schema"] = {**schema(fields), "required": list(fields)}
        if path == "/vendor-artisan/project-supply/{id}/match-invoice":
            fields = {"order_id": UUID, "version": I, "invoice_id": UUID, "digest": S}
            op["requestBody"]["content"]["application/json"]["schema"] = {**schema(fields), "required": list(fields)}
        if path == "/vendor-artisan/project-supply/evidence":
            project_photo_schema(op, internal=True)
        if path == "/vendor-artisan/admin/listings/{id}/document":
            review_document_schema(op, internal=True)
        if path in ("/vendor-artisan/project-supply/contracts/{id}/completion","/vendor-artisan/project-supply/contracts/{id}/progress"):
            params.append({"name": "digest", "in": "query", "required": True, "schema": S})
        if path=="/vendor-artisan/commerce/order-preferences/{id}":
            fields={"checkout_ref":UUID,"quote_id":UUID,"quote_digest":S}
            if method=="POST":
                fields["buyer_ref"]=UUID
                op["requestBody"]["content"]["application/json"]["schema"]={**schema({**fields,**ORDER_PREFERENCE}),"required":[*fields,"order_id","version","decision"]}
            else:
                params.extend({"name": k, "in": "query", "required": True, "schema": v} for k,v in fields.items())
        if path.startswith("/vendor-artisan/commerce/commitments/"):
            fields = {"buyer_ref": UUID, "checkout_ref": UUID, "quote_digest": S}
            if method == "POST":
                fields["quote_id"] = UUID
                if path.endswith("/authorize"):
                    fields.update(acceptance_id=UUID, terms_digest=S, amount_minor=I)
                if path.endswith("/orders"):
                    fields.update(acceptance_id=UUID, terms_digest=S, policy_id=UUID, policy_version=S, expires_at=TIME,
                                  lines={"type":"array","items":schema({"variant_id":UUID,"goods_minor":I,"seller_fee_minor":I,"tax_minor":I})})
                if path.endswith("/pickup"):
                    fields["window_ids"] = {"type":"array","items":UUID,"minItems":1,"uniqueItems":True}
                mandatory = list(fields)
                if path.endswith(("/pickup","/orders")):
                    fields["addresses"]=CHECKOUT_ADDRESSES
                op["requestBody"]["content"]["application/json"]["schema"] = {**schema(fields), "required": mandatory}
            else:
                params.extend({"name": k, "in": "query", "required": True, "schema": v} for k, v in fields.items())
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
    for method, path, auth, summary, body, _ in account_routes(cfg) + cfg["routes"]:
        headers = [{"key": "Content-Type", "value": "application/json"}]
        if auth != "public":
            headers.append({"key": "Authorization", "value": "Bearer {{" + domain.replace("-", "_") + "_access_token}}"})
        if method != "GET" and path != "/project-supply/evidence":
            headers.append({"key": "Idempotency-Key", "value": "{{$guid}}"})
        if "X-MFA-Code" in summary:
            headers.append({"key": "X-MFA-Code", "value": "{{admin_totp_code}}"})
        req = {"method": method, "header": headers, "url": {"raw": "{{gateway_url}}/api/v1/" + prefix + re.sub(r"\{(\w+)\}", r"{{\1}}", path), "host": ["{{gateway_url}}"],
                                                               "path": ["api", "v1", prefix] + [p for p in re.sub(r"\{(\w+)\}", r"{{\1}}", path).split("/") if p]}, "description": summary}
        if body:
            example = {k: ("{{" + k + "}}" if v.get("format") == "uuid" else 1 if v.get("type") == "integer" else True if v.get("type") == "boolean" else [] if v.get("type") == "array" else "") for k, v in body.items()}
            if path == "/project-supply/evidence":
                example.update(phase="AFTER", index=0, report_digest="{{report_digest}}")
            if path == "/workspaces/{id}/invitations":
                example = {"email": "worker@example.test", "permissions": ["ARTISAN_FIELD"]}
            req["body"] = {"mode": "raw", "raw": json.dumps(example, indent=2), "options": {"raw": {"language": "json"}}}
        if domain == "artisan" and path == "/memberships/{id}":
            req["url"]["raw"] += "?view=ARTISAN"
            req["url"]["query"] = [{"key": "view", "value": "ARTISAN"}]
        items.append({"name": method + " " + path, "request": req})
    return items


def check_unique_keys(source):
    # Python otherwise drops an earlier event contract if two entries
    # use the same literal key, including during --check.
    for node in ast.walk(ast.parse(source)):
        if not isinstance(node, ast.Dict):
            continue
        first = {}
        for key in node.keys:
            if isinstance(key, ast.Constant) and isinstance(key.value, str):
                if key.value in first:
                    raise SystemExit(f"Duplicate contract key {key.value!r} on lines {first[key.value]} and {key.lineno}")
                first[key.value] = key.lineno


def registry(domain):
    """Typed route and event registry exported by the service itself."""
    path = ROOT / "contracts/registry" / (domain + ".json")
    return json.loads(path.read_text(encoding="utf-8")) if path.exists() else None


def registry_operation(domain, op):
    ids = lambda name: UUID if name == "id" or name.endswith("_id") else S
    text = []
    if op["audience"] == "actor":
        text.append("Requires an ACTIVE account" + (" and the workspace permission " + op["permission"] if op.get("permission") else "") + ".")
    if op["audience"] == "client":
        text.append("Requires an institution API credential.")
    if op.get("mfa"):
        text.append("Requires a step-up proved with the authenticator app within the last ten minutes.")
    elif op.get("step_up"):
        text.append("Requires a step-up within the last ten minutes.")
    if op.get("callers"):
        text.append("Callers: " + ", ".join(op["callers"]) + ".")
    success = {"description": "Success"}
    if op["status"] != 204:
        success["content"] = {"application/json": {"schema": {"type": "object", "properties": {"data": op.get("response", {"type": "object"})}, "required": ["data"]}}}
    out = {"summary": op["summary"], "tags": [op["tag"]], "operationId": (("internal" if op["audience"] == "internal" else "") + domain + op["method"] + op["path"]).replace("/", "_").replace("{", "").replace("}", "").replace("-", "_"),
           "responses": {str(op["status"]): success, "default": {"description": "Platform error envelope", "content": {"application/json": {"schema": {"$ref": "#/components/schemas/Error"}}}}},
           "security": {"actor": [{"bearerAuth": []}], "public": [], "client": [{"institutionKey": []}], "internal": [{"serviceToken": []}]}[op["audience"]]}
    if text:
        out["description"] = " ".join(text)
    if op.get("permission"):
        out["x-permission"] = op["permission"]
    params = [{"name": p, "in": "path", "required": True, "schema": ids(p)} for p in re.findall(r"\{(\w+)\}", op["path"])]
    params += [{"name": q["name"], "in": "query", "required": q.get("required", False), "description": q["description"], "schema": S} for q in op.get("query", [])]
    if op.get("idempotency_key"):
        params.append({"name": "Idempotency-Key", "in": "header", "required": True, "schema": S})
    if params:
        out["parameters"] = params
    if op.get("request"):
        out["requestBody"] = {"required": True, "content": {"application/json": {"schema": op["request"]}}}
    return out


def example(s):
    if "enum" in s:
        return s["enum"][0]
    kind = s.get("type")
    if kind == "object":
        return {k: example(v) for k, v in s.get("properties", {}).items() if k in s.get("required", s.get("properties", {}))}
    return {"array": [], "integer": s.get("minimum", 1), "number": 1, "boolean": False}.get(kind, "{{id}}" if s.get("format") == "uuid" else "2030-01-01T09:00:00Z" if s.get("format") == "date-time" else "")


def merge_registry(domain, reg, public, internal, folder):
    error = public["components"]["schemas"]["Error"]
    internal["components"].setdefault("schemas", {})["Error"] = error
    if any(op["audience"] == "client" for op in reg["operations"]):
        public["components"]["securitySchemes"]["institutionKey"] = {"type": "apiKey", "in": "header", "name": "X-Institution-Key"}
    groups = {}
    for op in reg["operations"]:
        doc, prefix = (internal, "/internal/v1") if op["audience"] == "internal" else (public, "/api/v1/" + domain)
        paths = doc["paths"].setdefault(prefix + op["path"], {})
        paths[op["method"].lower()] = registry_operation(domain, op)
        if op["audience"] == "internal":
            continue
        var = re.sub(r"\{(\w+)\}", r"{{\1}}", op["path"])
        headers = [{"key": "Content-Type", "value": "application/json"}]
        if op["audience"] == "client":
            headers.append({"key": "X-Institution-Key", "value": "{{institution_api_key}}"})
        elif op["audience"] != "public":
            headers.append({"key": "Authorization", "value": "Bearer {{" + domain.replace("-", "_") + "_access_token}}"})
        if op.get("idempotency_key"):
            headers.append({"key": "Idempotency-Key", "value": "{{$guid}}"})
        req = {"method": op["method"], "header": headers, "url": {"raw": "{{gateway_url}}/api/v1/" + domain + var, "host": ["{{gateway_url}}"], "path": ["api", "v1", domain] + [p for p in var.split("/") if p]}, "description": op["summary"]}
        if op.get("request"):
            req["body"] = {"mode": "raw", "raw": json.dumps(example(op["request"]), indent=2), "options": {"raw": {"language": "json"}}}
        groups.setdefault(op["tag"], []).append({"name": op["method"] + " " + op["path"], "request": req})
    owned = {op["method"] + " " + op["path"] for op in reg["operations"]}
    folder["item"] = [i for i in folder["item"] if i["name"] not in owned] + [{"name": k, "item": v} for k, v in sorted(groups.items())]
    for doc in (public, internal):
        doc["paths"] = dict(sorted(doc["paths"].items()))


# The section of the contract for each first word of a path. Operations that
# the Marketplace registry owns bring their own.
MARKETPLACE_TAGS = {word: tag for tag, words in {
    "Sign-in and account": "auth me personal",
    "Linked accounts": "account-links link-requests",
    "Listings and stays": "listings checkouts passports managers",
    "Catalogue": "catalogue artisans services equipment product-recalls",
    "Goods orders": "commerce-carts commerce-checkouts saved-items pickup-permits pos-charges goods-schedules",
    "Made to order": "custom-orders rfqs quotes",
    "Product warranties": "product-warranties",
    "Trades and bookings": "service-requests service-bookings service-booking-alerts service-contracts service-period-payments service-warranties occurrences",
    "Goods with installation": "combined",
    "Equipment rentals": "rentals",
    "Professional Services": "professional-services",
    "Resident work": "resident-visits resident-issues",
    "Provider conversations": "communications",
    "Complaints, claims and reviews": "complaints incidents insurance reviews risk",
    "Comparisons": "comparisons",
}.items() for word in words.split()}


PROFESSIONAL_COMMITS = {(method, "/professional-services/client" + path) for method, path, kind, _ in client_operations.operations() if kind == "Commit"}


def marketplace_answers(doc):
    """Gives every Marketplace operation the shape of its answer: that of the
    owning registry, else the one recorded from the real services."""
    recorded = json.loads((ROOT / "contracts/registry/marketplace-answers.json").read_text(encoding="utf-8"))
    for path, item in doc["paths"].items():
        for method, op in item.items():
            short = (method.upper(), path.removeprefix("/api/v1/marketplace"))
            source = PROFESSIONAL.get(("marketplace", *short)) or {}
            if "tags" not in op:
                op["tags"] = [MARKETPLACE_TAGS[short[1].split("/")[1]]]
            if short in PROFESSIONAL_COMMITS:
                op["description"] = op.get("description", "") + " Requires a step-up within the last ten minutes (POST /auth/step-up)."
            data = source.get("response") or recorded.get(" ".join(short))
            if short[1].startswith("/professional-services/client/charges/{id}/"):
                data = {"pay": client_operations.CHECKOUT, "sync-payment": client_operations.PAID}.get(short[1].rsplit("/", 1)[1], data)
            for status, answer in op["responses"].items():
                if status == "204":
                    answer.pop("content", None)
                elif status.startswith("2") and data:
                    envelope = answer["content"]["application/json"]["schema"]
                    if envelope["properties"].get("data") == {"type": "object"}:
                        envelope["properties"]["data"] = data
    return client_operations.modern(doc)


def main():
    check_unique_keys(Path(__file__).read_text(encoding="utf-8-sig"))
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
        reg = registry(domain)
        signed = cfg["internal"] or reg and any(op["audience"] == "internal" for op in reg["operations"])
        public_doc, internal_doc = openapi(domain, cfg), internal_openapi(domain, cfg) if signed else None
        for etype, spec in (reg or {}).get("events", {}).items():
            cfg["events"][etype] = (spec["aggregate"], spec["payload"], spec["required"])
        if cfg["internal"]:
            outputs[ROOT / "contracts/internal/openapi" / (cfg["service"] + "-domain.yaml")] = internal_doc
        for etype, spec in sorted(cfg["events"].items()):
            outputs[ROOT / "contracts/events" / EVENT_DIRS[domain] / (etype + ".schema.json")] = json.dumps(event_schema(domain, cfg, etype, spec), indent=2) + "\n"
        folder_names = (cfg["folder"], cfg.get("legacy_folder", cfg["folder"]))
        folder = next(x for x in collection["item"] if x["name"] in folder_names)
        folder["name"] = cfg["folder"]
        folder["item"] = postman(domain, cfg, cfg.get("public_alias"))
        if cfg.get("public_alias"):
            folder["item"].append({"name": "Legacy Artisan routes", "item": postman(domain, cfg)})
        total += len(account_routes(cfg)) + len(cfg["routes"]) + len(cfg["internal"])
        if reg:
            merge_registry(domain, reg, public_doc, internal_doc, folder)
            documented = {(m, p) for m, p, *_ in account_routes(cfg) + cfg["routes"]}
            total += sum(op["audience"] == "internal" or (op["method"], op["path"]) not in documented for op in reg["operations"])
        if domain == "marketplace":
            public_doc = marketplace_answers(public_doc)
        outputs[ROOT / "contracts/public/openapi" / (domain + ".yaml")] = json.dumps(public_doc, indent=2) + "\n"
        if internal_doc:
            outputs[ROOT / "contracts/internal/openapi" / (cfg["service"] + "-domain.yaml")] = json.dumps(internal_doc, indent=2) + "\n"
    outputs[ROOT / "contracts/internal/openapi/administration.yaml"] = json.dumps(administration.internal(), indent=2) + "\n"
    outputs[ROOT / "services/admin-service/internal/centraladmin/commands.json"] = json.dumps(administration.commands(), indent=1, sort_keys=True) + "\n"
    existing = {v["key"] for v in collection.setdefault("variable", [])}
    for key in ["gateway_url", "marketplace_access_token", "property_manager_access_token", "artisan_access_token", "professional_services_access_token", "admin_access_token", "admin_totp_code", "institution_api_key"]:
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
