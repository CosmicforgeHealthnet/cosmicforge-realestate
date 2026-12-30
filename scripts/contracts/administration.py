"""The administration API, from the catalogue admin-service runs.

contracts/registry/administration.json is written by the service's own test, so
a route, permission or target cannot be documented differently from the code.
The body of an action is the body its owner documents for the target endpoint.
"""
import copy
import json
import re
from pathlib import Path

import yaml

ROOT = Path(__file__).resolve().parents[2]
S = {"type": "string"}
UUID = {"type": "string", "format": "uuid"}
TIME = {"type": "string", "format": "date-time"}
REASON = {"type": "string", "minLength": 5, "maxLength": 1000}
REFERENCE = {"type": "string", "minLength": 3, "maxLength": 200}
UUIDS = {"type": "array", "items": UUID, "maxItems": 50}
MFA = " Needs a fresh X-MFA-Code."


def body(required, **fields):
    return {"type": "object", "additionalProperties": False, "required": required, "properties": fields}


def one_of(*values):
    return {"type": "string", "enum": list(values)}


HOLD = body(["decision", "reason", "reference"], decision=one_of("RESTRICT", "SUSPEND", "RELEASE"), reason=REASON, reference=REFERENCE)
LISTING_HOLD = body(["decision", "reason", "reference"], decision=one_of("PAUSE", "WITHDRAW", "RELEASE"), reason=REASON, reference=REFERENCE)
ACCOUNT = body(["decision", "reason", "reference"], decision=one_of("SUSPEND", "REINSTATE", "SIGN_OUT"), reason=REASON, reference=REFERENCE)
WHY = body(["reason"], reason=REASON)

# Endpoints that only administration calls; they are documented here for both
# sides and published in contracts/internal/openapi/administration.yaml.
ORGANISATION = "/internal/v1/business-supply/platform/organisations/{id}"
POLICIES = "/internal/v1/property-operations/passports/policies"
REVIEWS = "/internal/v1/property-operations/passports/legal-reviews"
CASES = "/internal/v1/property-operations/passports/cases"
PURCHASES = "/internal/v1/property-operations/passports/purchases"
CLAIMS = "/internal/v1/property-operations/passports/claims"
PLACE_REVIEWS = "/internal/v1/property-operations/passports/reviews"
CHECK = {"type": "object", "additionalProperties": False, "required": ["code", "outcome", "method"], "properties": {
    "code": one_of("HOLDER_IDENTITY", "AUTHORITY_TO_OFFER", "TITLE_DOCUMENT", "DUPLICATES_AND_CONFLICTS", "ENCUMBRANCES", "PLANNING_AND_USE", "BOUNDARY", "CONTENT_ACCURACY"),
    "outcome": one_of("SATISFIED", "CONCERN", "NOT_APPLICABLE", "NOT_CHECKED"),
    "method": one_of("DOCUMENT_REVIEW", "IDENTITY_RECORD", "PROFESSIONAL_REPORT", "REGISTRY_EXTRACT_SUPPLIED", "PLATFORM_RECORDS", "NONE"), "reference": S, "note": S}}
TARGETS = {
    ("GET", REVIEWS): ("Properties that wait for a legal review", "property-operations-service", None),
    ("GET", REVIEWS + "/{id}"): ("Read a legal review with its documents and matches", "property-operations-service", None),
    ("POST", REVIEWS + "/{id}/decision"): ("Clear, refuse or revoke a property's legal review, or ask for documents", "property-operations-service", body(
        ["version", "decision", "reason"], version={"type": "integer", "minimum": 1}, decision=one_of("CLEAR", "REFUSE", "NEED_INFORMATION", "REVOKE"),
        checks={"type": "array", "items": CHECK}, limitations=S, valid_until=TIME, reason=REASON)),
    ("GET", CASES): ("Doubts about properties: reports and findings", "property-operations-service", None),
    ("GET", CASES + "/{id}"): ("Read a case about a property", "property-operations-service", None),
    ("POST", CASES + "/{id}/decision"): ("Hold a property, clear or confirm a doubt, or release the hold", "property-operations-service", body(
        ["version", "decision", "reason"], version={"type": "integer", "minimum": 1}, decision=one_of("HOLD", "CLEAR", "CONFIRM", "RELEASE"),
        notice={**S, "description": "What the holder is told. It never names who reported."}, reason=REASON)),
    ("GET", PURCHASES): ("Purchases whose documents wait for a review", "property-operations-service", None),
    ("GET", PURCHASES + "/{id}"): ("Read a purchase with its buyers, documents and claims", "property-operations-service", None),
    ("POST", PURCHASES + "/{id}/decision"): ("Decide the documents of a purchase, or hold it. It is a reading of documents, never an official registration", "property-operations-service", body(
        ["version", "decision", "reason"], version={"type": "integer", "minimum": 1}, decision=one_of("CLEAR", "INSUFFICIENT", "CONTEST", "HOLD", "RELEASE"),
        checks={"type": "array", "items": CHECK}, limitations=S, build={**one_of("CONFIRM", "REFUSE"), "description": "Required when the buyer asked for the right to build"}, build_until=TIME, reason=REASON)),
    ("GET", CLAIMS): ("Buyers who ask for the property they bought", "property-operations-service", None),
    ("GET", CLAIMS + "/{id}"): ("Read a claim with its purchase", "property-operations-service", None),
    ("POST", CLAIMS + "/{id}/decision"): ("Give a bought property to its buyer, refuse, or ask for evidence. The link, the consent, the purchase and the company are checked again", "property-operations-service", body(
        ["version", "decision", "reason_code", "reason"], version={"type": "integer", "minimum": 1}, decision=one_of("APPROVE", "REJECT", "NEED_EVIDENCE"),
        reason_code={"type": "string", "pattern": "^[A-Z][A-Z0-9_]{1,63}$"}, reason=REASON)),
    ("GET", PLACE_REVIEWS): ("Reviews that an owner or a company challenged, and appeals", "property-operations-service", None),
    ("POST", PLACE_REVIEWS + "/{id}/decision"): ("Keep or remove a challenged review. Another person decides the appeal", "property-operations-service", body(
        ["version", "decision", "reason"], version={"type": "integer", "minimum": 1}, decision=one_of("KEEP", "REMOVE"), reason=REASON)),
    ("POST", "/internal/v1/account-administration/{id}/decisions"): ("Suspend, reinstate or sign out an account", "marketplace-service, artisan-service, property-manager-service, professional-services-service", ACCOUNT),
    ("POST", ORGANISATION + "/decisions"): ("Restrict, suspend or release a company", "business-operations-service", HOLD),
    ("POST", ORGANISATION + "/listings/{listing_id}/decisions"): ("Pause, withdraw or release a company's listing", "business-operations-service", LISTING_HOLD),
    ("GET", POLICIES): ("What a property must prove before it is published", "property-operations-service", None),
    ("POST", POLICIES): ("Set what a property must prove before it is published", "property-operations-service", body(
        ["source_domain", "category", "policy_version", "requirements", "effective_from", "applies_to_live_from", "reason", "decision_reference"],
        source_domain=S, category=S, policy_version={"type": "integer", "minimum": 1}, requirements={"type": "array", "items": {"type": "object"}},
        effective_from=TIME, applies_to_live_from=TIME, reason=S, decision_reference=S)),
    ("POST", "/internal/v1/notifications/deliveries/{id}/retry"): ("Send a failed message again while it is still valid", "notification-service", WHY),
    ("POST", "/internal/v1/notifications/templates/{id}/retire"): ("Withdraw a version of a message text that is not the last one", "notification-service", WHY),
}

OWN = {
    "/staff/{id}/suspend": WHY, "/staff/{id}/reinstate": WHY, "/staff/{id}/sign-out": WHY, "/staff/{id}/second-factor/reset": WHY,
    "/staff/{id}/permissions": body(["permission", "effect", "reason"], permission=S, effect=one_of("ALLOW", "DENY", "CLEAR"), reason=REASON, expires_at=TIME),
    "/staff/{id}/central-identity": body(["staff_ref", "reason"], staff_ref={"type": "string", "maxLength": 128}, reason=REASON),
    "/investigations": body(["subject_service", "subject_type", "subject_id", "title", "severity", "note"], subject_service=S, subject_type=S, subject_id=UUID,
                            title={"type": "string", "minLength": 5, "maxLength": 200}, severity=one_of("LOW", "MEDIUM", "HIGH", "CRITICAL"), note=S, evidence_ids=UUIDS),
    "/investigations/{id}/entries": body(["kind", "note"], kind=one_of("NOTE", "EVIDENCE", "ACTION"), note=S, evidence_ids=UUIDS),
    "/investigations/{id}/conclusion": body(["outcome", "note"], outcome=one_of("CONFIRMED", "UNFOUNDED", "INCONCLUSIVE"), note=S, evidence_ids=UUIDS),
    "/money-operations/{id}/approve": body(["digest"], digest={"type": "string", "pattern": "^[a-f0-9]{64}$"}, note=S),
    "/money-operations/{id}/reject": body(["note"], note=REASON, digest=S),
}
QUERIES = {
    "/staff": ("cursor", "status", "role"), "/investigations": ("state", "severity", "subject_id"), "/money-operations": ("state",),
    "/audit-events": ("cursor", "actor_id", "target_id", "action"), "/records/{service}/{view}": ("cursor", "limit", "from", "to"),
    "/records/{service}/{view}/summary": ("from", "to"),
}
# The names Payment is given come from the people who sign.
PEOPLE = ("approvers", "actor_ref", "reviewer_ref", "executor_ref", "step_up_ref")


def catalogue():
    return json.loads((ROOT / "contracts/registry/administration.json").read_text(encoding="utf-8"))


def _anonymous(path):
    return re.sub(r"\{\w+\}", "{}", path)


def _inline(node, doc, depth=0):
    if isinstance(node, list):
        return [_inline(x, doc, depth) for x in node]
    if not isinstance(node, dict):
        return node
    if "$ref" in node:
        target = doc
        for part in node["$ref"].removeprefix("#/").split("/"):
            target = target[part]
        return {"type": "object"} if depth > 12 else _inline(target, doc, depth + 1)
    return {k: _inline(v, doc, depth) for k, v in node.items()}


def _documented():
    """Request bodies of the internal contracts by method and target."""
    out = {}
    for path in sorted((ROOT / "contracts/internal/openapi").glob("*.yaml")):
        if path.name in ("admin-service-domain.yaml", "administration.yaml"):
            continue
        text = path.read_text(encoding="utf-8-sig")
        doc = json.loads(text) if text.lstrip().startswith("{") else yaml.load(text, Loader=getattr(yaml, "CSafeLoader", yaml.SafeLoader))
        for route, methods in doc["paths"].items():
            for method, op in methods.items():
                if isinstance(op, dict) and method in ("get", "post", "put"):
                    schema = op.get("requestBody", {}).get("content", {}).get("application/json", {}).get("schema")
                    out[(method.upper(), _anonymous(route))] = (doc, schema)
    for (method, route), (_, _, schema) in TARGETS.items():
        out[(method, _anonymous(route))] = ({}, schema)
    return out


def routes():
    """(method, path, summary, body schema or None, status) of every route."""
    c, known, out = catalogue(), _documented(), []
    for op in c["operations"]:
        key = (op["method"], _anonymous(op["target"]))
        if key not in known:
            raise SystemExit(f"{op['id']}: {op['service']} does not document {op['method']} {op['target']}")
        schema, status = None, 200
        if op["kind"] == "ACTION" and not op["no_body"] or op["two_people"]:
            doc, schema = known[key]
            schema = _inline(copy.deepcopy(schema or {"type": "object"}), doc)
            if op["id"] == "payments.case.fact" or op["two_people"]:
                hidden = PEOPLE if op["two_people"] else ("actor_ref",)
                schema["properties"] = {k: v for k, v in schema.get("properties", {}).items() if k not in hidden}
                if "required" in schema:
                    schema["required"] = [k for k in schema["required"] if k not in hidden]
        summary = f"{op['title']}. Permission {op['permission']}; decided by {op['service']}."
        if op["two_people"]:
            schema, status = body(["reason", "operation"], reason=REASON, approvals={"type": "integer", "enum": [1, 2], "default": 1}, operation=schema), 202
            summary += " Proposes it: another person approves it before it runs."
        out.append((op["method"], op["path"], summary + (MFA if op["kind"] == "ACTION" else ""), schema, status))
    for op in c["own"]:
        act = op["kind"] == "ACTION"
        free = op["path"] in ("/investigations", "/investigations/{id}/entries")
        out.append((op["method"], op["path"], f"{op['title']}. Permission {op['permission']}." + (MFA if act and not free else ""), OWN[op["path"]] if act else None, 201 if act and op["path"] == "/investigations" else 200))
    out += [
        ("GET", "/permissions", "Your own roles and permissions, and whether you have a second factor.", None, 200),
        ("GET", "/roles", "Every role with its permissions. Permission staff.read.", None, 200),
        ("GET", "/records", "The record lists you may open.", None, 200),
        ("GET", "/records/{service}/{view}", "A record list of a service, newest first. Permission <module>.read of the list; every look is recorded.", None, 200),
        ("GET", "/records/{service}/{view}/summary", "The records of a list counted by state, with amounts by currency.", None, 200),
        ("GET", "/records/{service}/{view}/{id}", "One record of a list. Every look is recorded.", None, 200),
        ("GET", "/reports/{module}", "The totals of every list of a module. complete is false when a service did not answer.", None, 200),
    ]
    return out


SPECIAL = {"service": S, "view": S, "module": S, "template_key": S}


def shape(op, path, schema):
    """Completes a generated operation with what only administration has."""
    for p in op.get("parameters", []):
        if p["in"] == "path" and p["name"] in SPECIAL:
            p["schema"] = SPECIAL[p["name"]]
    for name in QUERIES.get(path, ()):
        op.setdefault("parameters", []).append({"name": name, "in": "query", "required": False, "schema": UUID if name.endswith("_id") or name == "cursor" else S})
    if schema:
        op["requestBody"]["content"]["application/json"]["schema"] = schema
    op["description"] = "Requires an ACTIVE account with the permission named in the summary, through a role or a single grant."


def registered(source_dir):
    """The routes administration.go registers by hand, plus the catalogue."""
    text = (source_dir / "administration.go").read_text(encoding="utf-8")
    text = text[text.index("func (s *svc) administration("):]
    text = text[:text.index("\n}\n")]
    out = [(m.upper(), p) for m, p in re.findall(r'\.(Get|Post)\("([^"]+)"', text)]
    return out + [(op["method"], op["path"]) for op in catalogue()["operations"]]


def internal():
    """The endpoints only administration calls, in one contract."""
    paths = {}
    error = {"description": "Platform error envelope"}
    data = lambda schema: {"200": {"description": "Success", "content": {"application/json": {"schema": {"type": "object", "required": ["data"], "properties": {"data": schema}}}}}, "default": error}
    listed = {"type": "object", "required": ["items"], "properties": {"items": {"type": "array", "items": {"type": "object"}}, "next_cursor": UUID}}
    views = {}
    for v in catalogue()["views"]:
        views.setdefault(v["name"], []).append(v["service"])
    every = "every service that keeps records"
    def add(method, path, summary, servers, answer, schema=None, query=()):
        op = {"summary": summary, "description": f"Served by {servers}. Only admin-service may call, and it must name the administrator it acts for.", "operationId": "administration" + re.sub(r"\W+", "_", method + path),
              "security": [{"serviceToken": []}], "responses": data(answer)}
        params = [{"name": n, "in": "path", "required": True, "schema": {"type": "string", "enum": sorted(views)} if n == "view" else UUID} for n in re.findall(r"\{(\w+)\}", path)]
        params += [{"name": n, "in": "query", "required": False, "schema": s} for n, s in query]
        if method == "POST":
            params.append({"name": "Idempotency-Key", "in": "header", "required": True, "schema": S})
            op["requestBody"] = {"required": True, "content": {"application/json": {"schema": schema}}}
        if params:
            op["parameters"] = params
        paths.setdefault(path, {})[method.lower()] = op
    prefix = "/internal/v1/oversight"
    span = (("from", TIME), ("to", TIME))
    add("GET", prefix, "The record lists this service offers, with their filters", every, listed)
    add("GET", prefix + "/{view}", "A record list, newest first. Each list also accepts the filters it names.", every, listed, query=(("cursor", UUID), ("limit", {"type": "integer", "minimum": 1, "maximum": 200}), *span))
    add("GET", prefix + "/{view}/summary", "The records of a list counted by state", every, {"type": "object"}, query=span)
    add("GET", prefix + "/{view}/{id}", "One record of a list", every, {"type": "object"})
    for (method, path), (summary, servers, schema) in TARGETS.items():
        add(method, path, summary, servers, {"type": "object"}, schema)
    return {"openapi": "3.1.0", "info": {"title": "Administration endpoints of the services", "version": "1.0.0", "description": "What every service offers to platform administration: its record lists, and the platform decisions on accounts, companies and listings. Never routed by the public gateway. The lists by service are in contracts/registry/administration.json."},
            "paths": dict(sorted(paths.items())), "components": {"securitySchemes": {"serviceToken": {"type": "http", "scheme": "bearer", "bearerFormat": "service JWT"}}}}


# What a later connection to Centralized Admin may ask for (dormant: see
# docs/architecture/CENTRALIZED_ADMIN.md). Its schemas accept these keywords.
KEYWORDS = {"type", "enum", "const", "pattern", "minLength", "maxLength", "minimum", "maximum", "items", "minItems", "maxItems", "uniqueItems", "properties", "required", "additionalProperties", "format"}


def _closed(node):
    """node in the keywords of the protocol, with every object closed, or None."""
    if not isinstance(node, dict) or any(k in node for k in ("oneOf", "anyOf", "allOf", "not", "$ref", "patternProperties")):
        return None
    out = {k: v for k, v in node.items() if k in KEYWORDS}
    if out.get("format") not in (None, "date-time", "uuid"):
        del out["format"]
    if node.get("nullable") and isinstance(out.get("type"), str):
        out["type"] = [out["type"], "null"]
    if "object" in (out.get("type") if isinstance(out.get("type"), list) else [out.get("type")]):
        if not out.get("properties"):
            return None
        out["properties"] = {k: _closed(v) for k, v in out["properties"].items()}
        if None in out["properties"].values():
            return None
        out["additionalProperties"] = False
    if "items" in out:
        out["items"] = _closed(out["items"])
        if out["items"] is None:
            return None
    return out or None


def commands():
    """The closed request schema of every action that names at most one record."""
    schemas = {(m, p): s for m, p, _, s, _ in routes()}
    out = {}
    for op in catalogue()["operations"]:
        if op["kind"] != "ACTION" or op["path"].count("{") > 1 or "{template_key}" in op["path"]:
            continue
        schema = schemas[(op["method"], op["path"])]
        closed = body([]) if schema is None else _closed(schema)
        if closed:
            out[op["id"]] = closed
    return out
