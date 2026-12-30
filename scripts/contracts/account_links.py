"""The Ownesto ID and linked accounts: the same operations in every application (ADR-0019).

shared/go/domainkit/account_link_routes.go serves them. check() compares the two."""
from pathlib import Path
import re

ROOT = Path(__file__).resolve().parents[2]
UUID = {"type": "string", "format": "uuid"}
TIME = {"type": "string", "format": "date-time"}
TEXT = {"type": "string"}
PRODUCT = {"enum": ["marketplace", "property-operations", "property-manager", "professional-services", "artisan"]}
OWNESTO = {"type": "string", "pattern": "^[A-HJ-NP-Z2-9]{10}$", "description": "Public and permanent; never a credential."}
VERSION = {"type": "integer", "minimum": 1, "description": "The version you read; 409 when it changed since."}
SCOPES = {"type": "array", "minItems": 1, "maxItems": 10, "uniqueItems": True, "items": TEXT}
EMAIL = {"type": "string", "format": "email", "maxLength": 254}
PHONE = {"type": "string", "pattern": "^\\+[1-9][0-9]{7,14}$"}


def obj(properties, required=None, **rest):
    return {"type": "object", "additionalProperties": False, "properties": properties, "required": list(properties) if required is None else required, **rest}


def maybe(schema):
    return {**schema, "type": [schema["type"], "null"]}


ID = obj({"product": PRODUCT, "ownesto_id": {"type": "string", "description": "Empty while PENDING. Public and permanent; never a credential."},
          "status": {"enum": ["ASSIGNED", "PENDING"]}, "can_link": {"type": "boolean"}})
REQUEST = obj({"id": UUID, "direction": {"enum": ["INCOMING", "OUTGOING"]}, "state": {"enum": ["PENDING", "APPROVED", "REJECTED", "CANCELLED", "EXPIRED", "REVIEW"]},
               "product": PRODUCT, "ownesto_id": {**OWNESTO, "description": "The requester's; only on an incoming request."},
               "masked_name": {"type": "string", "description": "The requester's; only on an incoming request."},
               "lookup_kind": {"enum": ["OWNESTO_ID", "EMAIL", "PHONE"]}, "purpose": TEXT, "scopes": SCOPES,
               "consent_hash": {"type": "string", "description": "Names exactly what was shown; an approval returns it."},
               "version": VERSION, "created_at": TIME, "expires_at": TIME, "decided_at": maybe(TIME)},
              ["id", "direction", "state", "product", "lookup_kind", "purpose", "scopes", "consent_hash", "version", "created_at", "expires_at", "decided_at"])
LINK = obj({"id": UUID, "product": PRODUCT, "ownesto_id": OWNESTO, "masked_name": TEXT, "scopes": SCOPES, "state": {"enum": ["ACTIVE", "SUSPENDED", "REVOKED"]},
            "sharing": {"enum": ["OPEN", "HELD"], "description": "HELD while either account is suspended or the link is."}, "reason": TEXT, "can_restore": {"type": "boolean"},
            "version": VERSION, "approved_at": TIME, "revoked_at": maybe(TIME)},
           ["id", "product", "ownesto_id", "masked_name", "scopes", "state", "sharing", "can_restore", "version", "approved_at", "revoked_at"])
HISTORY = obj({"id": UUID, "request_id": UUID, "link_id": maybe(UUID), "action": TEXT, "by": {"enum": ["YOU", "OTHER_ACCOUNT", "STAFF", "SYSTEM"]}, "product": PRODUCT,
               "ownesto_id": maybe(TEXT), "reason": maybe(TEXT), "scopes": {"type": "array", "items": TEXT}, "occurred_at": TIME})
NOTICE = obj({"id": UUID, "action": TEXT, "product": PRODUCT, "ownesto_id": TEXT, "request_id": UUID, "link_id": maybe(UUID), "message": TEXT, "occurred_at": TIME})
ANSWER = obj({"version": VERSION, "consent_hash": {"type": "string", "maxLength": 64, "description": "Required to approve."}, "reason": {"type": "string", "maxLength": 64}}, ["version"])
CHANGED = obj({"request": REQUEST, "link": LINK}, [], minProperties=1)
CHALLENGE = obj({"challenge_id": UUID, "channel": {"enum": ["EMAIL", "SMS"]}, "expires_at": TIME, "resend_after_seconds": {"type": "integer"}})
ASK = obj({"target_product": PRODUCT, "ownesto_id": {"type": "string", "maxLength": 20}, "email": EMAIL, "phone": PHONE,
           "contact_challenge_id": {**UUID, "description": "Required to search by a contact other than your own confirmed one."},
           "purpose": {"type": "string", "minLength": 3, "maxLength": 200}, "scopes": SCOPES}, ["target_product", "purpose", "scopes"])
CONTACT = obj({"email": EMAIL, "phone": PHONE}, [], minProperties=1, maxProperties=1)
PAGE = {"before": {**UUID, "description": "id of the last entry read, for the next page"}, "limit": {"type": "integer", "minimum": 1, "maximum": 100, "default": 20}}
STEP_UP = " Needs a confirmation that it is you from the last 15 minutes (403 STEP_UP_REQUIRED)."


def many(item):
    return {"type": "array", "items": item}


# (method, path, name, note, body, answer, status, query, idempotency key)
STEPS = [
    ("GET", "/me/ownesto-id", "readOwnestoId", "Read your permanent Ownesto ID. It is public, is never a credential, and may be PENDING for a moment after you register.", None, ID, 200, {}, False),
    ("GET", "/account-links", "listAccountLinks", "List your accounts in the other Ownesto applications that are linked with this one.", None, many(LINK), 200, {"ended": {"type": "boolean", "description": "Also list links that ended."}, **PAGE}, False),
    ("GET", "/account-links/history", "readAccountLinkHistory", "Read the history of your consent: every request, approval, refusal, suspension and end.", None, many(HISTORY), 200, PAGE, False),
    ("GET", "/account-links/notices", "readAccountLinkNotices", "Read the messages about your linked accounts.", None, many(NOTICE), 200, PAGE, False),
    ("POST", "/account-links/{id}/revoke", "revokeAccountLink", "End a link. Sharing stops at once and both accounts are told.", ANSWER, CHANGED, 200, {}, True),
    ("POST", "/account-links/{id}/report", "reportAccountLink", "Report a link that you did not approve. It is suspended and looked into.", ANSWER, CHANGED, 200, {}, True),
    ("POST", "/account-links/{id}/restore", "restoreAccountLink", "Restore a link that you reported, once it was looked into." + STEP_UP, ANSWER, CHANGED, 200, {}, True),
    ("POST", "/link-requests/contact-codes", "sendLinkContactCode", "Send a code to an email address or phone number that you want to search by, to show that it is yours. The answer never says whether an account has it." + STEP_UP, CONTACT, CHALLENGE, 202, {}, False),
    ("POST", "/link-requests/contact-codes/verify", "confirmLinkContact", "Confirm that contact with the code. The answer allows one search by it.", obj({"challenge_id": UUID, "code": {"type": "string", "pattern": "^[0-9]{6}$", "writeOnly": True}}),
     obj({"contact_challenge_id": UUID, "expires_at": TIME}), 200, {}, False),
    ("GET", "/link-requests", "listLinkRequests", "List the requests to link that you sent or received.", None, many(REQUEST), 200, {"direction": {"enum": ["incoming", "outgoing"]}, **PAGE}, False),
    ("POST", "/link-requests", "requestAccountLink", "Ask to link your account in another Ownesto application, named by exactly one of its Ownesto ID, email address or phone number. The answer never says whether that account exists. It has ten minutes to approve in its own application; nothing is linked before." + STEP_UP, ASK, REQUEST, 202, {}, True),
    ("POST", "/link-requests/{id}/approve", "approveLinkRequest", "Approve a request exactly as it was shown. Both accounts are then told in the application, by email and by SMS." + STEP_UP, ANSWER, CHANGED, 200, {}, True),
    ("POST", "/link-requests/{id}/reject", "rejectLinkRequest", "Refuse a request.", ANSWER, CHANGED, 200, {}, True),
    ("POST", "/link-requests/{id}/cancel", "cancelLinkRequest", "Withdraw a request that you sent.", ANSWER, CHANGED, 200, {}, True),
    ("POST", "/link-requests/{id}/report", "reportLinkRequest", "Refuse and report a request. That account cannot ask you again.", ANSWER, CHANGED, 200, {}, True),
]
OPERATIONS = [f"{step[0]} {step[1]}" for step in STEPS]
UNKEYED = [f"{step[0]} {step[1]}" for step in STEPS if step[0] == "POST" and not step[8]]
STEP_UP_BODY = {"challenge_id": UUID, "code": {"type": "string", "pattern": "^[0-9]{6}$"}}


def parameters(step):
    return [{"name": name, "in": "query", "schema": schema} for name, schema in step[7].items()]


def check():
    source = (ROOT / "shared/go/domainkit/account_link_routes.go").read_text()
    served = {(m, p, int(s), "Keyed: true" in rest) for m, p, s, rest in re.findall(r'\{Method: "(\w+)", Path: "([^"]+)", Status: (\d+),(.*)', source)}
    described = {(step[0], step[1], step[6], step[8]) for step in STEPS}
    if served != described:
        raise SystemExit(f"account_links.py does not match the served routes: {sorted(served ^ described)}")


check()
