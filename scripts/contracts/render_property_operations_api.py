"""Render the published canonical Property Operations endpoints."""
import account_links
import account_recovery
import argparse
import json
import re
from pathlib import Path

import yaml

ROOT = Path(__file__).resolve().parents[2]
SPEC = ROOT / "contracts/public/openapi/property-operations.v1.yaml"
OWNER = "INDIVIDUAL"
BUSINESS = "BUSINESS"
UUID = {"type": "string", "format": "uuid"}
ORIGIN = {"type": "string", "enum": ["OWNER", "BUSINESS"]}
PREFIX = "/api/v1/property-operations"
ROUTES = ROOT / "services/property-operations-service/internal/legacyview/routes.tsv"
WORK = ROOT / "services/property-operations-service/internal/app/testdata/professional_work.txt"
MARKET_SCHEMA = "../../schemas/property-operations-market.schema.json"
PASSPORT_SCHEMA = "../../schemas/property-operations-passport.schema.json"
PROJECT_SCHEMA = "../../schemas/property-operations-project-payment.schema.json"


def obj(fields, required=()):
    return {"type": "object", "properties": fields, "required": list(required), "additionalProperties": False}


def ref(name):
    return {"$ref": f"#/components/schemas/{name}"}


def envelope(schema):
    return obj({"data": schema}, ["data"])


def content(schema, description):
    return {"description": description, "content": {"application/json": {"schema": schema}}}


def operation(name, result=None, body=None, auth=True, parameters=(), headers=None, owner_list=False):
    response = envelope(result)
    if owner_list:
        response = obj({"data": {"type": "array", "items": result},
                        "page": {"$ref": "./individual-owner-domain.yaml#/components/schemas/Page"}}, ["data", "page"])
    responses = {"200": content(response, "Operation completed")} if result else {"204": {"description": "Operation completed"}}
    if headers:
        responses["200"]["headers"] = headers
    for code, description in (
        ("400", "Malformed request"), ("401", "Origin or canonical authentication required"),
        ("403", "Current operation authority is required"), ("404", "Resource is unavailable in this scope"),
        ("503", "A required authority is unavailable"),
    ):
        responses[code] = {"description": description}
    out = {"operationId": name, "security": [{"canonicalUser": []}] if auth else [], "responses": responses}
    if body:
        out["requestBody"] = {**content(body, "Request body"), "required": True}
    if parameters:
        out["parameters"] = list(parameters)
    return out


def path_id():
    return {"name": "id", "in": "path", "required": True, "schema": UUID}


def after():
    return {"name": "after", "in": "query", "schema": UUID}


def page(name):
    return obj({"items": {"type": "array", "items": ref(name)}, "next_cursor": UUID}, ["items"])


def project_payment_schemas():
    def fields(**properties):
        return {"type": "object", "properties": properties, "required": list(properties)}

    text = {"type": "string"}
    minor = {"type": "integer", "minimum": 0}
    amount = {"amount_minor": minor, "currency": text}
    payable = fields(kind=text, line_id=UUID, request_id=UUID, reference_id=UUID,
                     payee_workspace_id=UUID, payee_account_id=UUID, category_key=text,
                     evidence_digest=text, **amount)
    payable["properties"].update(invoice_id=UUID, receipt_digest=text)
    charge = fields(charge_id=UUID, source_domain=text, project_id=UUID, property_id=UUID,
                    grant_id=UUID, contract_id=UUID, sponsor_id=UUID, approved_payer_account_id=UUID,
                    approval_id={"type": ["string", "null"], "format": "uuid"}, payer_wallet_id=UUID,
                    payable=ref("ProjectPayable"), phase=text,
                    mode=text, amount_minor=minor, fee_minor=minor, tax_minor=minor, digest=text)
    charge["description"] = "Source IDs remain in the body. The canonical property ID is a separate response header."
    preview = fields(charge=ref("ProjectCharge"), approval_digest=text)
    receipt = fields(intent_id=UUID, collection_state=text, settlement_state=text,
                     funding_confirmed={"type": "boolean"}, remedy_review_required={"type": "boolean"},
                     refunded_minor=minor, reversed_minor=minor, refund_pending_minor=minor)
    receipt["properties"].update(allocation={"type": "object"}, external={})
    checkout = fields(intent_id=UUID, wallet_id=UUID, state=text, **amount)
    checkout["properties"]["checkout_url"] = text
    return {
        "ProjectPayable": payable,
        "ProjectCharge": charge,
        "ProjectPayables": fields(items={"type": ["array", "null"], "items": ref("ProjectPayable")}),
        "PersonalProjectChargePreview": preview,
        "BusinessProjectChargePreview": fields(**preview["properties"], approval_action=text, operation={
            "type": "object", "description": "Use this exact operation in the company's existing approval flow."
        }, **amount),
        "ProjectChargeStatus": {"oneOf": [
            fields(charge=ref("ProjectCharge"), state={"const": "AUTHORIZED"}),
            fields(charge=ref("ProjectCharge"), payment=ref("ProjectPaymentReceipt")),
        ]},
        "ProjectCheckout": checkout,
        "ProjectPaymentReceipt": receipt,
        "ExternalProjectPayment": fields(record_id=UUID, quote_id=UUID, provider_account_id=UUID, digest=text,
                                         state=text, settled_at={"type": "string", "format": "date-time"}, **amount),
        "ProjectRefundStatus": fields(refund_id=UUID, case_id=UUID, state=text, receipt=ref("ProjectPaymentReceipt"),
                                      **amount),
    }


def project_payment_paths():
    commands = (
        ("get", "/payables", "ListPayables", 200, "ProjectPayables", None),
        ("post", "/preview", "PreviewCharge", 200, "{scope}ProjectChargePreview", "Proposal"),
        ("post", "/authorize", "AuthorizeCharge", 201, "ProjectCharge", "{origin}Authorization"),
        ("get", "/{charge}", "ReadCharge", 200, "ProjectChargeStatus", None),
        ("post", "/{charge}/checkout", "StartCheckout", 201, "ProjectCheckout", None),
        ("post", "/{charge}/allocate", "AllocateVerifiedPayment", 200, "ProjectPaymentReceipt", None),
        ("post", "/{charge}/external", "RecordExternalPayment", 200, "ExternalProjectPayment", "ExternalReference"),
        ("post", "/{charge}/release", "ReleaseAcceptedEarnings", 200, "ProjectPaymentReceipt", None),
        ("get", "/{charge}/refunds/{refund}", "ReadRefund", 200, "ProjectRefundStatus", None),
    )
    paths = {}
    for scope, origin in (("Personal", "Owner"), ("Business", "Business")):
        personal = scope == "Personal"
        context = "Requires a current Owner session, qualifying property authority and consent." if personal else (
            "Requires an active company membership and finance and project permissions on the exact property."
        )
        for method, suffix, name, status, result, body in commands:
            path = "/" + scope.lower() + "/project-authorizations/{id}/payments" + suffix
            parameters = [path_id()]
            parameters[0]["description"] = "The original source-qualified project authorization ID."
            parameters.extend({"name": field, "in": "path", "required": True, "schema": UUID}
                              for field in ("charge", "refund") if "{" + field + "}" in suffix)
            idempotent = method == "post" and (personal or suffix == "/authorize")
            if idempotent:
                parameters.append({"name": "Idempotency-Key", "in": "header", "required": True,
                                   "schema": {"type": "string", "minLength": 1, "maxLength": 255,
                                              "pattern": "^[!-~]+$"}})
            if personal and method == "post":
                body = body or "Empty"
            body_schema = {"$ref": PROJECT_SCHEMA + "#/$defs/" + body.format(origin=origin)} if body else None
            headers = {"Cache-Control": {"schema": {"const": "no-store"}}}
            if status == 200:
                headers["X-Canonical-Property-ID"] = {"description": "Verified canonical property ID", "schema": UUID}
            spec = operation(scope + "Project" + name, ref(result.format(scope=scope)), body_schema,
                             parameters=parameters, headers=headers)
            if body == "Empty":
                spec["requestBody"]["required"] = False
            spec["description"] = context + (" Writes require fresh source authentication." if method == "post" else "")
            if not personal and suffix == "/authorize":
                spec["description"] += " Supply the existing company approval for the exact preview digest and charge."
            spec["responses"][str(status)] = spec["responses"].pop("200")
            spec["responses"]["409"] = {"description": "The project, approval, charge or payment state changed"}
            spec["responses"]["422"] = {"description": "A required command field or authority reference is invalid"}
            paths[path] = {method: spec}
    bound = set()
    for row in ROUTES.read_text(encoding="utf-8").splitlines():
        method, path, _, caller = row.split("\t")
        if "/project-authorizations/{id}/payments/" in path and caller == "api-gateway":
            bound.add((method.lower(), path))
    if {(method, PREFIX + path) for path, methods in paths.items() for method in methods} != bound:
        raise SystemExit("Canonical project payment routes differ from the Gateway bindings")
    return paths



def passport_schemas():
    text = {"type": "string"}
    when = {"type": "string", "format": "date-time"}
    maybe = {"type": ["string", "null"], "format": "date-time"}
    version = {"type": "integer", "minimum": 1}
    origin = {"enum": ["individual-owner", "business-operations"]}
    return {
        "PassportComponent": obj({
            "id": UUID, "version": version, "source": text, "property_ref": UUID, "report_id": UUID,
            "revision": {"type": "integer"}, "kind": text, "title": text, "public_summary": text,
            "visibility": {"enum": ["OWNER", "BUYER", "PUBLIC"]}, "manifest_digest": text, "state": text,
            "standing": text, "issuer": text, "disciplines": {"type": ["array", "null"], "items": text},
            "signed_at": maybe, "valid_until": maybe, "consented": {"type": "boolean"}, "updated_at": when,
            "verified": {"type": "boolean", "description": "A current signed record the holder accepted; no guarantee of title."},
        }),
        "PropertyPassport": obj({
            "source": origin, "property_id": UUID, "audience": text, "synced_at": maybe, "notice": text,
            "sections": {"description": "Facts of the property's own service that this audience may see."},
            "components": {"type": "array", "items": ref("PassportComponent")},
            "legal_review": {"oneOf": [ref("LegalClearance"), {"type": "null"}], "description": "The platform's legal review in force, or null."},
        }),
        "ReviewCheck": obj({"code": text, "outcome": {"enum": ["SATISFIED", "CONCERN", "NOT_APPLICABLE", "NOT_CHECKED"]}, "method": text, "reference": text, "note": text}, ["code", "outcome", "method"]),
        "LegalClearance": obj({"kind": {"const": "PLATFORM_LEGAL_REVIEW"}, "reviewed_at": when, "valid_until": when, "intended_use": text,
                               "checks": {"type": "array", "items": ref("ReviewCheck")}, "limitations": text, "notice": {**text, "description": "Show it with every clearance: a review of documents is no registry search and no guarantee."}}),
        "LegalReview": obj({
            "id": UUID, "source_domain": origin, "property_id": UUID, "holder_id": UUID, "holder_org": {"type": ["string", "null"]},
            "state": {"enum": ["REQUESTED", "INFORMATION_NEEDED", "CLEARED", "REFUSED", "REVOKED", "REPLACED"]}, "intended_use": text,
            "evidence": {"type": "array", "items": UUID}, "note": text,
            "signals": {"type": "array", "items": {"type": "object", "properties": {"code": {"enum": ["SAME_PARCEL", "SAME_ADDRESS", "BOUNDARY_OVERLAP", "OWNERSHIP_CONFLICT", "OPEN_DISPUTE"]}}}, "description": "Kinds of match the reviewer must explain. Other holders are never named."},
            "checks": {"type": "array", "items": ref("ReviewCheck")}, "limitations": text, "reason": text, "decided_by": {"type": "null"},
            "decided_at": maybe, "valid_until": maybe, "version": version, "created_at": when, "updated_at": when,
        }),
        "LegalReviews": obj({"items": {"type": "array", "items": ref("LegalReview")}}, ["items"]),
        "PropertyCase": obj({"id": UUID, "category": text, "state": {"enum": ["OPEN", "HELD", "ANSWERED", "APPEALED", "CLEARED", "CONFIRMED"]}, "held": {"type": "boolean", "description": "Publication is stopped."},
                             "notice": text, "answer": text, "can_answer": {"type": "boolean"}, "can_appeal": {"type": "boolean"}, "version": version, "updated_at": when}),
        "PropertyCases": obj({"items": {"type": "array", "items": ref("PropertyCase")}}, ["items"]),
        "MarketOffer": {"type": "object", "description": "A governed company record. `attributes` hold what the public reads and, once published, the proof that carried the publication.", "required": ["id", "kind", "state", "version"],
                        "properties": {"id": UUID, "scope_kind": {"enum": ["PROPERTY", "PARCEL", "DEVELOPMENT"]}, "scope_id": UUID, "subject_id": {"type": ["string", "null"]}, "kind": text,
                                       "state": {"enum": ["DRAFT", "IN_REVIEW", "PUBLISHED", "PAUSED", "COMPLETED", "WITHDRAWN"]}, "title": text, "amount_minor": {"type": "integer"}, "currency": text,
                                       "attributes": {"type": "object"}, "last_action": text, "version": version, "created_at": when}},
        "MarketOfferDetail": obj({"record": ref("MarketOffer"), "history": {"type": "array", "items": {"type": "object"}}}, ["record", "history"]),
        "MarketOffers": obj({"items": {"type": "array", "items": ref("MarketOffer")}, "limit": {"type": "integer"}, "offset": {"type": "integer"}}, ["items"]),
        "StayDeskRequest": obj({"id": UUID, "property_id": UUID, "reservation_id": UUID, "stay_id": {"type": ["string", "null"], "format": "uuid"}, "kind": text, "state": {"enum": ["OPEN", "ACKNOWLEDGED", "DONE", "DECLINED", "WITHDRAWN"]}, "statement": text, "details": {"type": "object"},
                                "answer": text, "outcome_reference": text, "guest_request_id": {"type": "string", "format": "uuid", "description": "The task that the house received"}, "version": version, "created_at": when, "updated_at": when}, ["id", "kind", "state", "statement", "version"]),
        "StayDeskRequests": obj({"items": {"type": "array", "items": ref("StayDeskRequest")}, "limit": {"type": "integer"}, "offset": {"type": "integer"}}, ["items"]),
        "PassportComponents": obj({"items": {"type": "array", "items": ref("PassportComponent")}}, ["items"]),
        "PassportGrant": obj({
            "id": UUID, "source": origin, "property_id": UUID, "grantee_domain": text, "grantee_id": UUID,
            "purpose": text, "expires_at": when, "ended_at": maybe, "end_reason": text, "created_at": when,
        }),
        "PassportGrants": obj({"items": {"type": "array", "items": ref("PassportGrant")}}, ["items"]),
        "PassportReport": {"type": "object", "description": "The signed report as Professional Services shares it with the holder."},
    }


def passport_paths():
    commands = (
        ("get", "", "ReadPassport", 200, "PropertyPassport", None),
        ("get", "/offers", "ListPassportOffers", 200, "PassportComponents", None),
        ("post", "/components/{component_id}/decide", "DecidePassportComponent", 200, "PassportComponent", "Decision"),
        ("get", "/components/{component_id}/report", "ReadPassportReport", 200, "PassportReport", None),
        ("get", "/grants", "ListPassportGrants", 200, "PassportGrants", None),
        ("post", "/grants", "SharePassport", 201, "PassportGrant", "Grant"),
        ("post", "/grants/{grant_id}/revoke", "EndPassportGrant", 200, "PassportGrant", "Empty"),
        ("get", "/legal-reviews", "ListLegalReviews", 200, "LegalReviews", None),
        ("post", "/legal-reviews", "RequestLegalReview", 201, "LegalReview", "LegalReviewRequest"),
        ("get", "/cases", "ListPropertyCases", 200, "PropertyCases", None),
        ("post", "/cases/{case_id}/answer", "AnswerPropertyCase", 200, "PropertyCase", "CaseAnswer"),
    )
    paths = {}
    for scope in ("Personal", "Business"):
        for method, suffix, name, status, result, body in commands:
            path = "/" + scope.lower() + "/properties/{property_id}/passport" + suffix
            parameters = [{"name": field, "in": "path", "required": True, "schema": UUID}
                          for field in ("property_id", "component_id", "grant_id", "case_id") if "{" + field + "}" in path]
            if method == "post":
                parameters.append({"name": "Idempotency-Key", "in": "header", "required": True, "schema": {"type": "string", "minLength": 1, "maxLength": 255}})
            spec = operation(scope + name, ref(result), {"$ref": PASSPORT_SCHEMA + "#/$defs/" + body} if body else None, parameters=parameters)
            if body == "Empty":
                spec["requestBody"]["required"] = False
            spec["description"] = ("Requires a current Owner session and authority over the property." if scope == "Personal" else
                                   "Requires an active company membership with permission on the exact property.")
            if method == "post" and body in ("Decision", "Grant"):
                spec["description"] += " Requires a fresh second factor."
            spec["responses"][str(status)] = spec["responses"].pop("200")
            spec["responses"]["409"] = {"description": "The record or the grant changed"}
            paths.setdefault(path, {})[method] = spec
    bound = set()
    for row in ROUTES.read_text(encoding="utf-8").splitlines():
        method, path, _, caller = row.split("\t")
        if "/passport" in path and caller == "api-gateway":
            bound.add((method.lower(), path))
    if {(method, PREFIX + path) for path, methods in paths.items() for method in methods} != bound:
        raise SystemExit("Canonical passport routes differ from the Gateway bindings")
    return paths


def market_paths():
    paths = {}
    key = {"name": "Idempotency-Key", "in": "header", "required": True, "schema": {"type": "string", "minLength": 1, "maxLength": 255}}
    record = {"name": "id", "in": "path", "required": True, "schema": UUID}
    page = [{"name": "limit", "in": "query", "schema": {"type": "integer", "minimum": 1, "maximum": 100}}, {"name": "offset", "in": "query", "schema": {"type": "integer", "minimum": 0}},
            {"name": "scope_id", "in": "query", "required": True, "schema": UUID}, {"name": "state", "in": "query", "schema": {"type": "string"}}]
    for kind in ("Market", "Development"):
        base = "/business/" + kind.lower() + "-offers"
        for method, path, name, status, result, body, parameters in (
                ("get", "", "List", 200, "MarketOffers", None, page), ("post", "", "Create", 201, "MarketOffer", kind + "Offer", [key]),
                ("get", "/{id}", "Get", 200, "MarketOfferDetail", None, [record]), ("post", "/{id}/transitions", "Move", 200, "MarketOffer", "OfferTransition", [record, key])):
            spec = operation(name + "Business" + kind + "Offer" + ("s" if name == "List" else ""), ref(result), {"$ref": MARKET_SCHEMA + "#/$defs/" + body} if body else None, parameters=parameters)
            spec["description"] = "Requires an active company membership with content permission on the exact place. Send a canonical property ID for a property, or the company inventory ID for a parcel or development. Property responses name the canonical ID in X-Canonical-Property-ID and retain source IDs in records."
            spec["responses"][str(status)] = spec["responses"].pop("200")
            spec["responses"]["409"] = {"description": "The offer changed, the place is taken or a proof is missing; `details` names each missing proof"}
            paths.setdefault(base + path, {})[method] = spec
    listed = [{"name": "property_id", "in": "query", "required": True, "schema": UUID}, {"name": "view", "in": "query", "schema": {"type": "string", "enum": ["ALL"]}, "description": "ALL adds answered requests; without it only those that wait, an emergency first"}] + page[:2]
    spec = operation("ListStayDeskRequests", ref("StayDeskRequests"), None, parameters=listed)
    spec["description"] = "What guests who booked through Marketplace ask of one property. Requires pms:read there."
    paths["/business/stay-desk/requests"] = {"get": spec}
    spec = operation("AnswerStayDeskRequest", ref("StayDeskRequest"), {"$ref": MARKET_SCHEMA + "#/$defs/StayDeskAnswer"}, parameters=[record, key])
    spec["description"] = "Requires pms:write. An accepted room request becomes a task for the house. An answer never changes the booking: change it first, then say DONE."
    spec["responses"]["409"] = {"description": "The request changed, was answered, or the booking does not show the change yet (OUTCOME_NOT_RECORDED)"}
    paths["/business/stay-desk/requests/{id}/answer"] = {"post": spec}
    return paths


def claim_schemas():
    text, when, number = {"type": "string"}, {"type": "string", "format": "date-time"}, {"type": "integer"}
    maybe = {"type": ["string", "null"], "format": "uuid"}
    def every(fields):
        return obj(fields, fields)
    facts = every({"payment": text, "possession": text, "registration": text})
    facts["description"] = "What the selling side recorded about each question, kept apart. A payment does not prove a title, and nothing here is an official registration."
    missing = {"type": "array", "items": text}
    common = {"title": text, "place": text, "is_unit": {"type": "boolean"}, "buyer_kind": {"type": "string", "enum": ["PERSON", "COMPANY"]}, "buyer_name": text,
              "share_bps": {"type": "integer", "minimum": 1, "maximum": 10000}, "title_state": {"type": "string", "enum": ["PENDING", "UNDER_REVIEW", "CLEARED", "INSUFFICIENT", "CONTESTED"]}, "facts": facts}
    step = every({"action": text, "from_state": text, "to_state": text, "summary": text, "created_at": when})
    claim = every({"id": UUID, "state": {"type": "string", "enum": ["REQUESTED", "EVIDENCE_REQUIRED", "UNDER_REVIEW", "APPROVED", "ATTACHED", "CONFLICT", "REJECTED", "WITHDRAWN", "EXPIRED", "CONTESTED"]},
                   "missing": missing, "workspace_id": UUID, **common, "statement": text, "evidence": {"type": "array", "items": UUID}, "contested": {"type": "boolean"}, "reason_code": text, "decision_reason": text,
                   "source_property_id": maybe, "origin": ORIGIN, "next_actions": missing, "notice": text, "expires_at": when, "version": number, "updated_at": when})
    claim["properties"]["history"] = {"type": "array", "items": step}
    return {
        "PropertyClaimCandidate": every({"candidate_ref": UUID, "consent_ref": UUID, "expected_version": number, **common, "closed_at": when, "registration_number": text, "joint": {"type": "boolean"}, "missing": missing}),
        "PropertyClaimCandidates": every({"items": {"type": "array", "items": ref("PropertyClaimCandidate")}, "waiting_at_marketplace": {**number, "description": "Purchases of a linked account that the buyer has not shared yet. Nothing else is said about them."}}),
        "PropertyClaim": claim,
        "PropertyClaims": every({"items": {"type": "array", "items": ref("PropertyClaim")}}),
        "SoldClaim": every({"id": UUID, "source_property_id": UUID, "source_unit_id": maybe, "sale_id": UUID, "title": text, "state": text, "can_contest": {"type": "boolean"}, "version": number, "updated_at": when}),
        "SoldClaims": every({"items": {"type": "array", "items": ref("SoldClaim")}}),
        "WorksPermission": every({"id": UUID, "source_domain": text, "tenancy_id": UUID, "property_id": UUID, "unit_id": maybe, "title": text, "works": text, "state": {"type": "string", "enum": ["REQUESTED", "GRANTED", "REFUSED", "WITHDRAWN", "REVOKED"]}, "conditions": text, "until": {"type": ["string", "null"], "format": "date-time"}, "answered_at": {"type": ["string", "null"], "format": "date-time"}, "files": {**number, "description": "How many files the tenant added. Open one by its position, from 0."}, "version": number, "created_at": when}),
        "WorksPermissions": every({"items": {"type": "array", "items": ref("WorksPermission")}}),
        "OccupancyChange": every({"id": UUID, "source_domain": text, "tenancy_id": UUID, "property_id": UUID, "unit_id": maybe, "title": text, "leaving_name": {**text, "description": "Empty when nobody leaves."}, "joining_name": {**text, "description": "Empty when nobody joins."}, "joining_role": {"type": "string", "enum": ["", "ROOMMATE", "CO_TENANT", "OCCUPANT"]}, "takes_over": text, "effective_on": {"type": "string", "format": "date"}, "reason": text, "state": {"type": "string", "enum": ["REQUESTED", "APPROVED", "REFUSED", "WITHDRAWN", "DECLINED", "AGREED"], "description": "APPROVED waits for whoever joins; AGREED is in force."}, "conditions": text, "releases_leaving": {"type": "boolean"}, "answered_at": {"type": ["string", "null"], "format": "date-time"}, "addendum": {**text, "description": "The words that were approved. Empty before."}, "addendum_digest": text, "agreed_at": {"type": ["string", "null"], "format": "date-time"}, "version": number, "created_at": when}),
        "OccupancyChanges": every({"items": {"type": "array", "items": ref("OccupancyChange")}}),
        **relation_schemas(text, when, number, maybe, every),
        "WorksPermissionFile": {"type": "object", "description": "A download link of a few minutes.", "additionalProperties": True},
    }


DEAL_FILES = ["TITLE", "SURVEY", "PLANNING", "VALUATION", "INSPECTION", "TAX", "LEGAL", "FINANCIAL", "SPECIFICATION", "PROGRESS", "OTHER"]
PASS_PURPOSES = ["VIEWING", "CHECK_IN", "OCCUPANCY", "MAINTENANCE", "MOVE_IN", "MOVE_OUT"]
PASS_METHODS = ["CODE", "DIGITAL_KEY", "KEY", "CARD", "LOCKBOX", "IN_PERSON"]


def relation_schemas(text, when, number, maybe, every):
    """Conversations with customers, and what customers say in public."""
    side = {"type": "string", "enum": ["CUSTOMER", "HOLDER"]}
    perhaps, score = {"type": ["string", "null"]}, {"type": ["integer", "null"], "minimum": 1, "maximum": 5}
    later = {"type": ["string", "null"], "format": "date-time"}
    talk = every({"id": UUID, "source_domain": text, "kind": text, "record_id": UUID, "property_id": UUID, "title": text, "customer_name": text, "unread": number, "i_shared_contact": {"type": "boolean"}, "they_shared_contact": {"type": "boolean"},
                  "their_contact": {**perhaps, "description": "Shown only while both sides share theirs."}, "open": {"type": "boolean", "description": "Whether something new can be said."}, "version": number, "created_at": when, "updated_at": when})
    message = every({"id": UUID, "side": side, "mine": {"type": "boolean"}, "body": text, "files": {**number, "description": "Open one by its position, from 0."}, "warnings": {"type": "array", "items": {"type": "string", "enum": ["PAYMENT_OUTSIDE", "CONTACT_DETAILS"]}}, "created_at": when})
    call = every({"id": UUID, "asked_by": side, "mode": {"type": "string", "enum": ["VOICE", "VIDEO"]}, "starts_at": when, "topic": text, "state": {"type": "string", "enum": ["ASKED", "AGREED", "DECLINED", "CANCELLED"]}, "version": number})
    ratings = {k: score for k in ("accuracy", "communication", "cleanliness", "maintenance", "safety", "value", "service")}
    return {
        "CustomerConversation": talk, "CustomerMessage": message, "CustomerCall": call,
        "CustomerConversations": every({"items": {"type": "array", "items": ref("CustomerConversation")}}),
        "CustomerConversationPage": every({"conversation": ref("CustomerConversation"), "messages": {"type": "array", "items": ref("CustomerMessage")}, "next_before": maybe, "calls": {"type": "array", "items": ref("CustomerCall")}}),
        "CustomerReview": every({"id": UUID, "source_domain": text, "kind": text, "record_id": UUID, "listing_id": maybe, "property_id": UUID, "overall": {"type": "integer", "minimum": 1, "maximum": 5}, **ratings, "body": text, "benefit": text,
                                 "state": {"type": "string", "enum": ["PUBLISHED", "CHALLENGED", "REMOVED", "APPEALED"]}, "response": text, "responded_at": later, "challenge": text, "challenge_note": text, "decision_reason": text, "appeal": text, "can_appeal": {"type": "boolean"}, "version": number, "created_at": when, "updated_at": when}),
        "CustomerAccess": every({"id": UUID, "source_domain": text, "kind": text, "record_id": UUID, "property_id": UUID, "title": text, "purpose": {"type": "string", "enum": PASS_PURPOSES}, "method": {"type": "string", "enum": PASS_METHODS}, "device": text,
                                 "manual_fallback": {**text, "description": "What to do when the device does not work."}, "has_code": {"type": "boolean"}, "one_time": {"type": "boolean"}, "starts_at": when, "ends_at": when,
                                 "state": {"type": "string", "enum": ["NOT_YET", "VALID", "USED", "COMPROMISED", "REVOKED", "ENDED"]}, "reset_due": {"type": "boolean", "description": "The lock may still accept what ended. Reset it, then record RESET_DONE."}, "device_failed_at": later, "version": number, "created_at": when,
                                 "history": {"type": ["array", "null"], "items": every({"by": text, "action": text, "note": text, "at": when})}}),
        "CustomerAccessList": every({"items": {"type": "array", "items": ref("CustomerAccess")}}),
        "FinancingStatuses": every({"items": {"type": "array", "items": every({"request_id": UUID, "source_domain": text, "kind": text, "record_id": UUID, "property_id": UUID, "status": {"type": "string", "enum": ["PENDING", "MET", "NOT_MET", "NO_LONGER_SHARED"]}, "updated_at": when})}}),
        "SharedDealFile": every({"id": UUID, "deal": every({"source_domain": text, "kind": text, "record_id": UUID}), "property_id": UUID, "category": {"type": "string", "enum": DEAL_FILES}, "title": text, "expires_at": when, "withdrawn_at": {"type": ["string", "null"], "format": "date-time"}, "reads": {"type": "integer"}, "last_read_at": {"type": ["string", "null"], "format": "date-time"}, "created_at": when}),
        "SharedDealFiles": every({"items": {"type": "array", "items": ref("SharedDealFile")}}),
        "Remedy": every({"id": UUID, "source_domain": text, "kind": text, "record_id": UUID, "property_id": UUID, "title": text, "reason": {"type": "string", "enum": ["DELAY", "VARIATION", "CANCELLATION", "UNMET_CONDITION"]},
                         "wanted": {"type": "string", "enum": ["REFUND", "COMPENSATION", "NEW_DATE", "OTHER_UNIT", "REPAIR", "CANCEL_WITH_REFUND"]}, "statement": text, "facts": {"type": "object", "description": "What was on record when the customer asked."}, "facts_support_it": {"type": "boolean"},
                         "state": {"type": "string", "enum": ["ASKED", "OFFERED", "ACCEPTED", "REFUSED", "DONE", "CONFIRMED", "ESCALATED", "WITHDRAWN"]}, "answer": text, "amount_minor": {"type": ["integer", "null"], "format": "int64"}, "currency": {"type": ["string", "null"]}, "due_on": {"type": ["string", "null"], "format": "date-time"},
                         "reference": text, "answer_by": when, "version": number, "created_at": when, "updated_at": when, "history": {"type": ["array", "null"], "items": every({"by": text, "action": text, "note": text, "at": when})}}),
        "Remedies": every({"items": {"type": "array", "items": ref("Remedy")}}),
        "CustomerReviews": every({"items": {"type": "array", "items": ref("CustomerReview")}}),
    }


def relation_paths(key):
    def named(name, kind=None):
        return {"name": name, "in": "path", "required": True, "schema": kind or UUID}
    at = {"name": "property_id", "in": "query", "required": True, "schema": UUID}
    pages = [{"name": "before", "in": "query", "schema": UUID}, {"name": "limit", "in": "query", "schema": {"type": "integer", "minimum": 1, "maximum": 100}}]
    talk, thread, version = "/workspaces/{id}/conversations/{thread_id}", named("thread_id"), {"type": "integer", "minimum": 1}
    write = [path_id(), thread, key]
    def words(n):
        return {"type": "string", "minLength": 1, "maxLength": n}
    return (
        ("get", "/workspaces/{id}/conversations", "listCustomerConversations", 200, "CustomerConversations", None, [path_id(), at], "What customers write about one property. Staff of a company need `support:read` there."),
        ("get", talk, "getCustomerConversation", 200, "CustomerConversationPage", None, [path_id(), thread, *pages], "One conversation, newest message first. Contacts stay hidden until both sides share theirs."),
        ("post", talk + "/messages", "writeToCustomer", 200, "CustomerConversationPage", obj({"text": words(4000), "files": {"type": "array", "items": UUID, "maxItems": 5}}, ["text"]), write, "Answers the customer. Staff of a company need `support:write` at the property. A text cannot be changed later."),
        ("post", talk + "/read", "markCustomerMessagesRead", 200, "CustomerConversationPage", obj({"message_id": UUID}, ["message_id"]), write, "Marks everything up to a message as read."),
        ("post", talk + "/contact", "shareContactWithCustomer", 200, "CustomerConversationPage", obj({"contact": {"type": "string", "maxLength": 200}}, ["contact"]), write, "Shares a direct contact, or takes it back with an empty one."),
        ("post", talk + "/calls", "askCustomerForCall", 200, "CustomerConversationPage", obj({"mode": {"type": "string", "enum": ["VOICE", "VIDEO"]}, "starts_at": {"type": "string", "format": "date-time"}, "topic": {"type": "string", "minLength": 3, "maxLength": 300}}, ["mode", "starts_at", "topic"]), write, "Asks for a call at a time."),
        ("post", talk + "/calls/{call_id}/answer", "answerCustomerCall", 200, "CustomerConversationPage", obj({"version": version, "decision": {"type": "string", "enum": ["AGREE", "DECLINE", "CANCEL"]}}, ["version", "decision"]), [path_id(), thread, named("call_id"), key], "Agrees to a call, declines it or cancels it."),
        ("get", talk + "/messages/{message_id}/files/{position}", "getCustomerConversationFile", 200, "WorksPermissionFile", None, [path_id(), thread, named("message_id"), named("position", {"type": "integer", "minimum": 0, "maximum": 4})], "A download link of a few minutes to one file of a message."),
        ("get", "/workspaces/{id}/customer-access", "listCustomerAccess", 200, "CustomerAccessList", None, [path_id(), at], "Codes, keys, cards and lockboxes that customers have for one property. No code is shown. Staff need `pms:read` there."),
        ("get", "/workspaces/{id}/customer-access/{pass_id}", "getCustomerAccess", 200, "CustomerAccess", None, [path_id(), named("pass_id")], "One access with its history."),
        ("post", "/workspaces/{id}/customer-access", "giveCustomerAccess", 201, "CustomerAccess", obj({"record_id": UUID, "kind": {"type": "string", "enum": ["viewing", "shortlet", "tenancy"]}, "property_id": UUID, "purpose": {"type": "string", "enum": PASS_PURPOSES}, "method": {"type": "string", "enum": PASS_METHODS}, "device": {"type": "string", "maxLength": 200}, "code": {"type": "string", "maxLength": 64, "description": "Kept encrypted, and shown to the customer only while the access is valid."}, "manual_fallback": {"type": "string", "maxLength": 1000, "description": "Needed for a code, a digital key and a lockbox."}, "one_time": {"type": "boolean"}, "starts_at": {"type": "string", "format": "date-time"}, "ends_at": {"type": "string", "format": "date-time"}}, ["record_id", "kind", "property_id", "purpose", "method", "starts_at", "ends_at"]), [path_id(), key], "Gives the customer of a visit, stay or lease a way in. It ends with that record, also when it ends early. Staff need `pms:write` there."),
        ("post", "/workspaces/{id}/customer-access/{pass_id}/steps", "stepCustomerAccess", 200, "CustomerAccess", obj({"version": version, "action": {"type": "string", "enum": ["HANDED_OVER", "RETURNED", "COMPROMISED", "DEVICE_FAILED", "MANUAL_ACCESS", "DEVICE_WORKS", "REVOKE", "RESET_DONE"]}, "note": {"type": "string", "maxLength": 1000}}, ["version", "action"]), [path_id(), named("pass_id"), key], "Records what happened. REVOKE needs a reason; after a reset record RESET_DONE."),
        ("get", "/workspaces/{id}/customer-files", "listCustomerFiles", 200, "SharedDealFiles", None, [path_id(), at], "Documents shared with customers of deals at one property, and when they were read. Staff need `pms:read` there."),
        ("get", "/workspaces/{id}/construction-files/{file_id}", "openConstructionFile", 200, "WorksPermissionFile", None, [path_id(), named("file_id")], "Open a paper of a finished building that came with the place, as the passport lists it. Only whoever holds the place today reads it, and only if the buyer agreed to hand over the documents. A signed professional report is opened among the passport's components."),
        ("post", "/workspaces/{id}/customer-files", "shareCustomerFile", 201, "SharedDealFile", obj({"kind": {"type": "string", "enum": ["sale", "tenancy", "shortlet", "sale_transaction", "land_transaction", "development_allocation"]}, "record_id": UUID, "property_id": UUID, "media_id": UUID, "category": {"type": "string", "enum": DEAL_FILES}, "title": {"type": "string", "minLength": 3, "maxLength": 200}, "expires_at": {"type": "string", "format": "date-time"}}, ["kind", "record_id", "property_id", "media_id", "category", "title", "expires_at"]), [path_id(), key], "Share one document with the customer of one deal, for at most a year. Nobody else sees it. Staff need `pms:write` there."),
        ("post", "/workspaces/{id}/customer-files/{file_id}/withdraw", "withdrawCustomerFile", 200, "SharedDealFile", obj({}, []), [path_id(), named("file_id"), key], "End the sharing now. The history of who read it stays."),
        ("get", "/workspaces/{id}/remedies", "listRemedies", 200, "Remedies", None, [path_id(), at], "What customers ask for when a promise about one property was not kept, with the recorded facts."),
        ("post", "/workspaces/{id}/remedies/{remedy_id}/steps", "stepRemedy", 200, "Remedy", obj({"version": version, "action": {"type": "string", "enum": ["OFFER", "REFUSE", "DONE"]}, "note": {"type": "string", "maxLength": 2000}, "amount_minor": {"type": "integer", "format": "int64", "minimum": 1}, "currency": {"type": "string", "pattern": "^[A-Z]{3}$"}, "due_on": {"type": "string", "format": "date"}, "reference": {"type": "string", "maxLength": 200, "description": "For DONE: the refund or the document that shows it."}}, ["version", "action"]), [path_id(), named("remedy_id"), key], "Offer, refuse, or state that an accepted remedy was done. It moves no money: a refund runs in Payment."),
        ("get", "/workspaces/{id}/financing-statuses", "listFinancingStatuses", 200, "FinancingStatuses", None, [path_id(), at], "Whether the financing of a customer is pending, met or not, where the customer agreed to share it. No other financial information is held."),
        ("get", "/workspaces/{id}/customer-reviews", "listCustomerReviews", 200, "CustomerReviews", None, [path_id(), at], "What customers say about one property after a deal that took place. The customer is not named. Staff need `reviews:read` there."),
        ("post", "/workspaces/{id}/customer-reviews/{review_id}/answer", "answerCustomerReview", 200, "CustomerReview", obj({"version": version, "action": {"type": "string", "enum": ["RESPOND", "CHALLENGE"]}, "reason": {"type": "string", "enum": ["FACTUALLY_WRONG", "NOT_THIS_PLACE", "ABUSIVE", "PRIVATE_DATA", "FRAUDULENT"]}, "text": {"type": "string", "minLength": 3, "maxLength": 2000}}, ["version", "action", "text"]), [path_id(), named("review_id"), key], "Responds in public once, or asks the platform to look at a review. A challenged review stays visible until the platform decides."),
    )


def claim_paths():
    """A buyer receives what they bought before they had an account here."""
    key = {"name": "Idempotency-Key", "in": "header", "required": True, "schema": {"type": "string", "minLength": 1, "maxLength": 255}}
    claim_id = {"name": "claim_id", "in": "path", "required": True, "schema": UUID}
    step = obj({"version": {"type": "integer", "minimum": 1}, "statement": {"type": "string", "maxLength": 2000}, "evidence": {"type": "array", "items": UUID, "maxItems": 20}}, ["version"])
    start = {"candidate_ref": UUID, "workspace_id": UUID, "consent_ref": UUID, "expected_version": {"type": "integer", "minimum": 1}}
    conflict = "The purchase, the share, the account link or the workspace does not allow it now, or the version is old; `code` says which"
    paths = {}
    for method, path, name, status, result, body, parameters, note in (
            ("get", "/property-claims", "listPropertyClaims", 200, "PropertyClaims", None, [], "Every claim of the signed-in person."),
            ("get", "/property-claims/candidates", "listPropertyClaimCandidates", 200, "PropertyClaimCandidates", None, [], "Purchases that a linked Marketplace account of the same person shared. There is no search: another buyer's purchase cannot be found."),
            ("post", "/property-claims", "startPropertyClaim", 201, "PropertyClaim", obj(start, start), [key], "Asks for one shared purchase in one verified workspace: a person's purchase in their personal workspace, a company's purchase in the workspace of that company, by its representative."),
            ("get", "/property-claims/{id}", "getPropertyClaim", 200, "PropertyClaim", None, [path_id()], "A claim with its history."),
            ("post", "/property-claims/{id}/confirm", "confirmPropertyClaim", 200, "PropertyClaim", step, [path_id(), key], "Sends the claim to a reviewer. Everything is checked again."),
            ("post", "/property-claims/{id}/correct", "correctPropertyClaim", 200, "PropertyClaim", step, [path_id(), key], "Adds a statement or evidence."),
            ("post", "/property-claims/{id}/withdraw", "withdrawPropertyClaim", 200, "PropertyClaim", step, [path_id(), key], "Ends a claim that is not decided."),
            ("post", "/property-claims/{id}/contest", "contestPropertyClaim", 200, "PropertyClaim", step, [path_id(), key], "Asks another reviewer to look at a refusal."),
            ("get", "/workspaces/{id}/sold-claims", "listSoldPropertyClaims", 200, "SoldClaims", None, [path_id()], "Claims on properties that this workspace sold. The buyer is not named."),
            ("post", "/workspaces/{id}/sold-claims/{claim_id}/contest", "contestSoldPropertyClaim", 200, "SoldClaims", step, [path_id(), claim_id, key], "The seller objects. Before the decision a second reviewer decides; afterwards a case is opened and nothing moves back by itself."),
            ("get", "/workspaces/{id}/works-permissions", "listWorksPermissions", 200, "WorksPermissions", None, [path_id()], "What tenants of this workspace asked to be allowed to do in their place."),
            ("get", "/workspaces/{id}/works-permissions/{permission_id}/files/{position}", "getWorksPermissionFile", 200, "WorksPermissionFile", None, [path_id(), {"name": "permission_id", "in": "path", "required": True, "schema": UUID}, {"name": "position", "in": "path", "required": True, "schema": {"type": "integer", "minimum": 0}}], "One file that the tenant added."),
            ("post", "/workspaces/{id}/works-permissions/{permission_id}/answer", "answerWorksPermission", 200, "WorksPermission", obj({"version": {"type": "integer", "minimum": 1}, "decision": {"type": "string", "enum": ["GRANT", "REFUSE", "REVOKE"]}, "conditions": {"type": "string", "maxLength": 2000}, "until": {"type": "string", "format": "date"}}, ["version", "decision"]), [path_id(), {"name": "permission_id", "in": "path", "required": True, "schema": UUID}, key], "Grants until a day, refuses or takes a permission back. Taking it back stops contracts and payments that rely on it."),
            ("get", "/workspaces/{id}/occupancy-changes", "listOccupancyChanges", 200, "OccupancyChanges", None, [path_id()], "Who is to leave or join in rented places of this workspace, as the tenants asked."),
            ("post", "/workspaces/{id}/occupancy-changes/{change_id}/answer", "answerOccupancyChange", 200, "OccupancyChange", obj({"version": {"type": "integer", "minimum": 1}, "decision": {"type": "string", "enum": ["APPROVE", "REFUSE"]}, "conditions": {"type": "string", "maxLength": 2000}, "releases_leaving": {"type": "boolean"}}, ["version", "decision"]), [path_id(), {"name": "change_id", "in": "path", "required": True, "schema": UUID}, key], "Approves, which writes the addendum, or refuses with a reason. Somebody who joins then agrees to the addendum at Marketplace. The tenancy stays with whoever signed it."),
            *relation_paths(key)):
        spec = operation(name, ref(result), body, parameters=parameters)
        spec["description"] = note
        spec["responses"][str(status)] = spec["responses"].pop("200")
        if body:
            spec["responses"]["409"] = {"description": conflict}
        paths.setdefault(path, {})[method] = spec
    return paths


def sign_in_schemas():
    text = {"type": "string"}
    when = {"type": "string", "format": "date-time"}
    steps = {"type": "array", "items": {"enum": ["EMAIL_VERIFICATION", "MFA_ENROLMENT", "COMPANY_IDENTITY", "SIGN_IN"]}}
    token = {"type": "string", "description": "Opens the listed set-up steps only. It is not an access token."}
    methods = {"type": "array", "items": {"enum": ["TOTP", "RECOVERY_CODE", "SMS", "EMAIL"]}}
    factor = obj({"status": {"const": "MFA_REQUIRED"}, "mfa_token": text, "methods": methods, "delivery_queued": {"type": "boolean"},
                  "expires_at": when}, ["status", "mfa_token", "methods"])
    return {
        "SignInAnswer": {"oneOf": [
            obj({"status": {"const": "AUTHENTICATED"}, "tokens": ref("Session")}, ["status", "tokens"]),
            obj({"status": {"const": "MFA_REQUIRED"}, "mfa_token": text, "methods": methods}, ["status", "mfa_token", "methods"]),
            obj({"status": {"enum": ["SETUP_REQUIRED", "SIGN_IN_REQUIRED"]}, "setup_token": token,
                 "expires_at": when, "required": steps}, ["status", "required"]),
        ]},
        "FactorEnrolment": {"type": "object", "description": "The new second factor, shown once. An authenticator app reads `secret`.", "properties": {"secret": text, "otpauth_uri": text}},
        "FactorConfirmed": obj({"recovery_codes": {"type": ["array", "null"], "items": text}, "required": steps}, ["recovery_codes", "required"]),
        "CodeSent": {"type": "object", "description": "The code itself is never returned.", "required": ["challenge_id", "channel", "expires_at"],
                     "properties": {"challenge_id": UUID, "channel": {"enum": ["EMAIL", "SMS"]}, "destination_hint": text, "expires_at": when}},
        "CompanyFactor": {"oneOf": [factor, obj({"status": {"const": "CONSENT_REQUIRED"}}, ["status"])]},
        "CompanyDecided": {"oneOf": [factor, obj({"decision": {"enum": ["ATTACH", "KEEP_SEPARATE"]}, "required": steps}, ["decision", "required"])]},
        "StepUp": obj({"verified": {"const": True}, "expires_at": when}, ["verified", "expires_at"]),
        "IdentityLinked": {"oneOf": [obj({"status": {"const": "LINKED"}}, ["status"]), factor]},
        "Company": obj({"organisation_id": UUID, "organisation_state": text}, ["organisation_id", "organisation_state"]),
        "OriginAccess": obj({"origin": ORIGIN, "organisation_id": UUID, "access_token": text, "token_type": {"const": "Bearer"}, "expires_at": when}, ["origin", "access_token", "token_type", "expires_at"]),
        "WorkspaceSource": obj({"origin": ORIGIN, "organisation_id": UUID, "name": text, "role": {"enum": ["OWNER", "REPRESENTATIVE", "STAFF"]},
                                "verified": {"type": "boolean"}, "workspace_id": UUID}, ["origin", "name", "role", "verified"]),
        "PropertySource": obj({"origin": ORIGIN, "source_property_id": UUID, "property_id": UUID, "name": text}, ["origin", "source_property_id"]),
    }


def sign_in_paths():
    text = {"type": "string"}
    secret = {"type": "string", "writeOnly": True}
    email = {"type": "string", "format": "email"}
    phone = {"type": "string", "pattern": "^\\+[1-9][0-9]{7,14}$"}
    answer, sent = ref("SignInAnswer"), ref("CodeSent")
    method = {"enum": ["TOTP", "RECOVERY_CODE", "SMS", "EMAIL"]}
    code = {"mfa_token": secret, "method": method, "code": secret}
    proof = {"challenge_id": UUID, "code": secret}
    setup = {"setup_token": secret}
    done = {"type": "object"}
    commands = {
        "/auth/register": ("registerIdentity", sent, obj({"email": email, "phone": phone, "display_name": text, "locale": text}, ["email", "phone", "display_name"]), False, 202,
                     "Registers one person with an email address and a phone number, whatever they will use the account for, and sends a code to the address. Companies are created or joined later from the same account. No password exists."),
        "/auth/login": ("signIn", sent, {**obj({"email": email, "phone": phone}), "minProperties": 1, "maxProperties": 1}, False, 202,
                  "Sends a sign-in code to the given email address or phone number. The answer is the same when no account uses it."),
        "/auth/otp/verify": ("verifySignInCode", answer, obj(proof, proof), False, 200,
                  "Signs in with the code. A code expires, works once and allows a limited number of attempts."),
        "/auth/mfa/send": ("sendSecondFactorCode", sent, obj({"mfa_token": secret, "method": {"enum": ["SMS", "EMAIL"]}}, ["mfa_token", "method"]), False, 202, "Sends a second-factor code by the chosen channel."),
        "/auth/mfa/verify": ("verifySecondFactor", answer, obj(code, code), False, 200, "Completes the sign-in with the second factor."),
        "/auth/setup/email/send": ("sendSetupEmailCode", sent, obj(setup, setup), False, 202, "Sends the code that verifies the email address, after a first sign-in by phone."),
        "/auth/setup/email/confirm": ("confirmSetupEmail", done, obj({**setup, **proof}, ["setup_token", "challenge_id", "code"]), False, 200, "Verifies the email address."),
        "/auth/setup/mfa/start": ("startSetupFactor", ref("FactorEnrolment"), obj(setup, setup), False, 201, "Starts the second factor that every account needs before its first session."),
        "/auth/setup/mfa/confirm": ("confirmSetupFactor", ref("FactorConfirmed"), obj({**setup, "code": secret}, ["setup_token", "code"]), False, 200, "The recovery codes are shown once."),
        "/auth/setup/company/start": ("startCompanyDecision", ref("CompanyFactor"), obj(setup, setup), False, 200,
                  "For a person whose address already had a separate company sign-in. Asks for that sign-in's own second factor if it had one."),
        "/auth/setup/company": ("decideCompanyIdentity", ref("CompanyDecided"), obj({**setup, "decision": {"enum": ["ATTACH", "KEEP_SEPARATE"]}, **code}, ["setup_token", "decision"]), False, 200,
                  "ATTACH joins the earlier company sign-in, with its companies and history, to this person. KEEP_SEPARATE leaves it alone; it can still be attached later. Nothing is joined without this decision."),
        "/auth/setup/complete": ("completeSetup", answer, obj(setup, setup), False, 200, "Ends set-up. The person signs in again if the session has no second factor yet."),
        "/auth/step-up/challenge": ("startStepUp", sent, obj({"method": {"enum": ["SMS", "EMAIL"]}}, ["method"]), True, 202, "Sends a second-factor code. An authenticator app needs no challenge."),
        "/auth/step-up": ("stepUp", ref("StepUp"), obj({"method": method, "code": secret, "challenge_id": UUID}, ["method", "code"]), True, 200,
                    "Repeats the person's second factor once, for all their workspaces."),
        "/auth/phone/start": ("startPhoneChange", sent, obj({"phone": phone}, ["phone"]), True, 202, "Sends a code to a phone number. Replacing a proven number needs a recent second factor."),
        "/auth/phone/confirm": ("confirmPhoneChange", done, obj(proof, proof), True, 200, "Proves the phone number."),
        "/auth/email/start": ("startEmailChange", sent, obj({"email": email}, ["email"]), True, 202, "Sends a code to the new address. Needs a recent second factor."),
        "/auth/email/confirm": ("confirmEmailChange", done, obj(proof, proof), True, 200, "Changes the address for the person and for their company work."),
        "/auth/identities/login": ("startIdentityLink", sent, obj({"email": email}, ["email"]), True, 202, "Starts attaching an earlier company sign-in. The code goes to that sign-in's own address, and the answer never says whether one exists."),
        "/auth/identities/verify": ("linkIdentity", ref("IdentityLinked"), obj({**proof, "mfa_token": secret, "method": method, "consent": {"const": True}}, ["code", "consent"]), True, 200,
                  "Attaches it. Send challenge_id with its code first; if the answer is MFA_REQUIRED, send mfa_token, method and code. The signed-in person needs a recent second factor too."),
        "/auth/invitations/accept": ("acceptCompanyInvitation", done, obj({"invitation_token": secret}, ["invitation_token"]), True, 200,
                               "Joins a company with the signed-in person's own account. The invitation must name their proven email address."),
        "/auth/origin-access": ("openOriginAccess", ref("OriginAccess"), obj({"origin": ORIGIN, "organisation_id": UUID}, ["origin"]), True, 200,
                  "A short-lived access token for the earlier personal (OWNER) or company (BUSINESS, with organisation_id) API, so that it needs no sign-in of its own."),
        "/companies": ("createCompany", ref("Company"), obj({"name": text}, ["name"]), True, 201,
                  "Creates a company for the signed-in person, who becomes its owner. No other registration or credential is needed. Send an Idempotency-Key."),
    }
    paths = {}
    for path, (name, result, body, auth, status, note) in commands.items():
        spec = operation(name, result, body, auth=auth)
        spec["description"] = note
        if status != 200:
            spec["responses"][str(status)] = spec["responses"].pop("200")
        spec["responses"]["422"] = {"description": "A code, token or value is not acceptable"}
        spec["responses"]["429"] = {"description": "Too many attempts; see Retry-After"}
        paths[path] = {"post": spec}
    for path, name, note, body, result, status in account_recovery.STEPS:
        spec = operation(name, result or done, body, auth=False)
        spec["description"] = note
        if result is None:
            spec["responses"][str(status)] = {"description": "Done"}
            del spec["responses"]["200"]
        elif status != 200:
            spec["responses"][str(status)] = spec["responses"].pop("200")
        spec["responses"]["401"] = {"description": "The recovery does not exist or is no longer open"}
        spec["responses"]["422"] = {"description": "A code, contact or file is not acceptable"}
        spec["responses"]["429"] = {"description": "Too many attempts; see Retry-After"}
        paths[path] = {"post": spec}
    for step in account_links.STEPS:
        method, path, name, note, body, result, status, _, keyed = step
        params = [path_id()] if "{id}" in path else []
        params += account_links.parameters(step)
        if keyed:
            params.append({"name": "Idempotency-Key", "in": "header", "required": True, "schema": {"type": "string", "minLength": 1, "maxLength": 255}})
        spec = operation(name, result, body, parameters=params)
        spec["description"] = note
        if status != 200:
            spec["responses"][str(status)] = spec["responses"].pop("200")
        if method == "POST":
            spec["responses"]["409"] = {"description": "It changed since it was read, or was already decided"}
            spec["responses"]["422"] = {"description": "A value is not acceptable"}
            spec["responses"]["429"] = {"description": "Too many attempts; see Retry-After"}
        paths.setdefault(path, {})[method.lower()] = spec
    for action in ("forgot", "reset", "change"):
        spec = operation("password" + action.title() + "Removed", done, auth=False)
        spec.update(deprecated=True, description="Passwords are not used. Always 410 PASSWORDS_NOT_USED.", responses={"410": {"description": "Passwords are not used"}})
        paths["/auth/password/" + action] = {"post": spec}
    return paths


def professional_work_paths():
    """The appointments, projects, approvals and sale rooms of each origin,
    with its own request and answer, for the selected canonical workspace."""
    documents = {"personal": ("/api/v1/owner/", ("individual-owner-domain.yaml", "individual-owner.yaml")),
                 "business": ("/api/v1/business/", ("business-operations.yaml",))}
    # Company offers and the guest desk share the workspace resolver with professional
    # work, but its contract is defined in market_paths, not an origin spec.
    market = market_paths()
    desk = {method.upper() + ":" + path.lstrip("/")
            for path, operations in market.items() if path.startswith("/business/")
            for method in operations}
    loaded, paths = {}, {}
    for line in WORK.read_text(encoding="utf-8").split():
        if line in desk:
            desk.remove(line)
            continue
        method, name = line.split(":", 1)
        view, rest = name.split("/", 1)
        base, files = documents[view]
        blank = lambda path: re.sub(r"{\w+}", "{}", path)
        found = None
        for file in files:
            if file not in loaded:
                raw = (ROOT / "contracts/public/openapi" / file).read_text(encoding="utf-8")
                loaded[file] = yaml.load(raw, Loader=yaml.CSafeLoader)
            for path, operations in loaded[file]["paths"].items():
                if blank(path) in (blank(base + rest), blank("/" + rest)) and method.lower() in operations:
                    found = file, path, operations[method.lower()]
        if not found:
            raise SystemExit("No origin contract for " + line)
        file, source, spec = found
        at = f"./{file}#/paths/" + source.replace("~", "~0").replace("/", "~1") + "/" + method.lower()
        parameters = [{"name": n, "in": "path", "required": True, "schema": UUID} for n in re.findall(r"{(\w+)}", name)]
        parameters += [{"$ref": f"{at}/parameters/{i}"} for i, p in enumerate(spec.get("parameters", []))
                       if "$ref" in p or p["in"] != "path"]
        out = {"operationId": view + "Work_" + method.lower() + "_" + re.sub(r"\W+", "_", rest).strip("_"),
               "summary": spec.get("summary", rest).replace(source, PREFIX + "/" + name),
               "description": f"Works like `{method} {source}` of `{file}`, for the selected {view} workspace. Property references are canonical property IDs; the answer keeps the origin's IDs and names the canonical property in X-Canonical-Property-ID.",
               "security": [{"canonicalUser": []}], "parameters": parameters,
               "responses": {status: {"$ref": f"{at}/responses/{status}"} for status in spec["responses"]}}
        if "requestBody" in spec:
            out["requestBody"] = {"$ref": at + "/requestBody"}
        paths.setdefault("/" + name, {})[method.lower()] = out
    if desk:
        raise SystemExit("Unreviewed canonical marketplace routes: " + ", ".join(sorted(desk)))
    return paths


def build():
    text = {"type": "string"}
    datetime = {"type": "string", "format": "date-time"}
    boolean = {"type": "boolean"}
    version = {"type": "integer", "minimum": 1}
    exchange = {"origin": ORIGIN, "access_token": {"type": "string", "writeOnly": True}}
    schemas = {
        "Account": obj({"id": UUID, "state": text, "version": version,
                        "origins": {"type": "array", "items": ORIGIN}}, ["id", "state", "version", "origins"]),
        "Workspace": obj({"id": UUID, "name": text, "kind": {"type": "string", "enum": [OWNER, BUSINESS]},
                          "role": {"type": "string", "enum": ["OWNER", "REPRESENTATIVE", "STAFF"]},
                          "membership_version": version}, ["id", "name", "kind", "role", "membership_version"]),
        "Property": obj({"id": UUID, "state": {"type": "string", "enum": ["DRAFT", "VERIFIED"]},
                         "version": version}, ["id", "state", "version"]),
        "Session": obj({"account_id": UUID, "session_id": UUID, "access_token": text, "refresh_token": text,
                        "access_token_expires_at": datetime, "refresh_token_expires_at": datetime,
                        "token_type": {"const": "Bearer"}},
                       ["account_id", "session_id", "access_token", "refresh_token",
                        "access_token_expires_at", "refresh_token_expires_at", "token_type"]),
        "ScopedSession": obj({"workspace": ref("Workspace"), "session_id": UUID, "access_token": text,
                              "access_token_expires_at": datetime},
                             ["workspace", "session_id", "access_token", "access_token_expires_at"]),
    }
    paths = {
        "/auth/exchange": {"post": operation("exchangeOriginSession", ref("Session"),
              obj({**exchange, "create_account": boolean}, exchange), auth=False)},
        "/auth/refresh": {"post": operation("refreshPropertyOperationsSession", ref("Session"),
              obj({"refresh_token": {"type": "string", "writeOnly": True}}, ["refresh_token"]), auth=False)},
        "/auth/link": {"post": operation("linkVerifiedOrigin", body=obj({**exchange, "consent": {"const": True}}, [*exchange, "consent"]))},
        "/auth/logout": {"post": operation("logoutPropertyOperationsSession")},
        "/account": {"get": operation("getCanonicalAccount", ref("Account"))},
        "/workspaces": {"get": operation("listWorkspaces", page("Workspace"), parameters=[after()])},
        "/workspaces/import-origin": {"post": operation("importVerifiedWorkspace", ref("Workspace"), obj({"origin": ORIGIN, "organisation_id": UUID}, ["origin"]))},
        "/workspaces/origins": {"get": operation("listLegalContexts", obj({"items": {"type": "array", "items": ref("WorkspaceSource")}}, ["items"]))},
        "/workspaces/{id}/properties/origins": {"get": operation("listPropertyReferences", page("PropertySource"), parameters=[path_id(), after()])},
        "/workspaces/{id}/switch": {"post": operation("selectWorkspace", ref("ScopedSession"), parameters=[path_id()])},
        "/workspaces/{id}/properties": {"get": operation("listWorkspaceProperties", page("Property"), parameters=[path_id(), after()])},
        "/workspaces/{id}/properties/import-origin": {"post": operation("importVerifiedProperty", ref("Property"),
                  obj({"origin": ORIGIN, "source_property_id": UUID}, ["origin", "source_property_id"]), parameters=[path_id()])},
        "/properties/{id}": {"get": operation("getCanonicalProperty", ref("Property"), parameters=[path_id()])},
    }

    graph_root = {**UUID, "description": "Original Business property ID. Use the canonical property ID in the path."}
    graph_counts = {"type": "object", "additionalProperties": {"type": "integer", "minimum": 0}}
    graph_limit = {"type": "integer", "minimum": 1, "maximum": 100, "default": 50}
    graph_offset = {"type": "integer", "minimum": 0, "maximum": 100000, "default": 0}
    schemas["BusinessGraphNode"] = obj({
        "id": UUID, "kind": {"type": "string", "enum": [
            "PROPERTY", "BUILDING", "BLOCK", "FLOOR", "UNIT", "ROOM_TYPE", "ROOM",
            "FACILITY", "COMMON_AREA", "ASSET", "PORTFOLIO"]},
        "name": text, "state": text, "version": version,
        "parent_id": {**UUID, "description": "Visible physical parent within this source property"},
        "room_type_id": {**UUID, "description": "Visible room type within this source property"},
    }, ["id", "kind", "name", "state", "version"])
    schemas["BusinessGraphHierarchy"] = obj({
        "root_id": graph_root, "items": {"type": "array", "items": ref("BusinessGraphNode")},
        "active_counts_on_page": graph_counts, "limit": graph_limit, "offset": graph_offset,
    }, ["root_id", "items", "active_counts_on_page", "limit", "offset"])
    schemas["BusinessGraphSummary"] = obj({
        "root_id": graph_root, "visible_count": {"type": "integer", "minimum": 1},
        "counts_by_kind": graph_counts, "active_counts_by_kind": graph_counts, "counts_by_state": graph_counts,
    }, ["root_id", "visible_count", "counts_by_kind", "active_counts_by_kind", "counts_by_state"])
    views = {
        "/business/inventory-nodes/{id}/hierarchy": ("getBusinessInventoryHierarchy", ref("BusinessGraphHierarchy")),
        "/business/inventory-nodes/{id}/summary": ("getBusinessInventorySummary", ref("BusinessGraphSummary")),
        "/personal/properties/{id}": ("getPersonalPropertyDetail",
             {"$ref": "./individual-owner-domain.yaml#/components/schemas/PropertyView"}),
        "/business/properties/{id}": ("getBusinessPropertyDetail",
             {"type": "object", "description": "Original Business inventory node view",
              "required": ["id", "kind", "name"],
              "properties": {"id": UUID, "kind": {"const": "PROPERTY"}, "name": text,
                             "state": text, "version": version}}),
    }
    views["/personal/properties/{id}/ownership"] = ("getPersonalPropertyOwnership", {"type": "object"})
    owner_lists = {
        "assets": ("listPersonalPropertyAssets", "AssetView"),
        "history": ("getPersonalPropertyHistory", "HistoryView"),
        "parcels": ("listPersonalPropertyParcels", "ParcelView"),
        "units": ("listPersonalPropertyUnits", "UnitView"),
        "utilities": ("listPersonalPropertyUtilities", "UtilityAccountView"),
        "meter-readings": ("listPersonalPropertyMeterReadings", "MeterReadingView"),
        "utility-bills": ("listPersonalPropertyUtilityBills", "UtilityBillView"),
        "observations": ("listPersonalPropertyObservations", "ObservationView"),
        "preventive-schedules": ("listPersonalPropertyPreventiveSchedules", "PreventiveView"),
    }
    for subpath, (name, model) in owner_lists.items():
        views[f"/personal/properties/{{id}}/{subpath}"] = (
            name, {"$ref": f"./individual-owner-domain.yaml#/components/schemas/{model}"})
    for subpath, name in {
        "facilities": "listBusinessPropertyFacilities", "room-types": "listBusinessPropertyRoomTypes",
        "rooms": "listBusinessPropertyRooms", "units": "listBusinessPropertyUnits",
    }.items():
        views[f"/business/properties/{{id}}/{subpath}"] = (name, {
            "type": "object", "required": ["items"], "properties": {"items": {"type": "array", "items": {"type": "object"}}},
        })
    for path, (name, body) in views.items():
        filters = {
            "getBusinessInventoryHierarchy": {"limit": graph_limit, "offset": graph_offset},
            "listPersonalPropertyAssets": {"include_retired": boolean},
            "listPersonalPropertyUnits": {"include_archived": boolean},
            "getPersonalPropertyHistory": {"cursor": text, "limit": version},
            "listPersonalPropertyMeterReadings": {"utility_account_id": UUID},
            "listPersonalPropertyUtilityBills": {"utility_account_id": UUID},
            "listPersonalPropertyObservations": {"kind": {"type": "string",
                "enum": ["LAND_INSPECTION", "LAND_ISSUE", "COMMERCIAL_INSPECTION", "FIT_OUT_REQUEST"]}},
        }.get(name, {})
        if name.startswith("listBusinessProperty"):
            filters = {"limit": version, "offset": {"type": "integer", "minimum": 0},
                       "state": text, "q": text, "branch_id": UUID}
        parameters = [path_id(), *({"name": k, "in": "query", "schema": v} for k, v in filters.items())]
        if path.startswith("/business/inventory-nodes/"):
            parameters[0]["description"] = "Canonical property ID in the selected workspace. No arbitrary node lookup."
        paths[path] = {"get": operation(name, body, parameters=parameters,
            owner_list=path.startswith("/personal/") and path.rsplit("/", 1)[-1] in owner_lists,
            headers={"X-Canonical-Property-ID": {"description": "Verified canonical property ID", "schema": UUID}})}
    paths.update(project_payment_paths())
    schemas.update(project_payment_schemas())
    paths.update(passport_paths())
    schemas.update(passport_schemas())
    paths.update(market_paths())
    paths.update(claim_paths())
    schemas.update(claim_schemas())
    paths.update(sign_in_paths())
    schemas.update(sign_in_schemas())
    paths.update(professional_work_paths())
    return {
        "openapi": "3.1.0",
        "info": {"title": "CosmicForge Property Operations API", "version": "1.2.0",
                 "description": "Canonical account, legal workspace and property routes for the consolidation candidate."},
        "paths": {PREFIX + path: ops for path, ops in paths.items()},
        "components": {
            "securitySchemes": {"canonicalUser": {"type": "http", "scheme": "bearer", "bearerFormat": "JWT"}},
            "schemas": schemas,
        },
    }


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--check", action="store_true")
    args = parser.parse_args()
    rendered = json.dumps(build(), indent=2, ensure_ascii=False) + chr(10)
    if args.check:
        if SPEC.read_text(encoding="utf-8") != rendered:
            raise SystemExit("Canonical Property Operations API needs regeneration")
    else:
        SPEC.write_text(rendered, encoding="utf-8", newline=chr(10))


if __name__ == "__main__":
    main()
