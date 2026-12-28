"""Render the published canonical Property Operations endpoints."""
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
        }),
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
    )
    paths = {}
    for scope in ("Personal", "Business"):
        for method, suffix, name, status, result, body in commands:
            path = "/" + scope.lower() + "/properties/{property_id}/passport" + suffix
            parameters = [{"name": field, "in": "path", "required": True, "schema": UUID}
                          for field in ("property_id", "component_id", "grant_id") if "{" + field + "}" in path]
            if method == "post":
                parameters.append({"name": "Idempotency-Key", "in": "header", "required": True, "schema": {"type": "string", "minLength": 1, "maxLength": 255}})
            spec = operation(scope + name, ref(result), {"$ref": PASSPORT_SCHEMA + "#/$defs/" + body} if body else None, parameters=parameters)
            if body == "Empty":
                spec["requestBody"]["required"] = False
            spec["description"] = ("Requires a current Owner session and authority over the property." if scope == "Personal" else
                                   "Requires an active company membership with permission on the exact property.")
            if method == "post" and body != "Empty":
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


def sign_in_schemas():
    text = {"type": "string"}
    when = {"type": "string", "format": "date-time"}
    steps = {"type": "array", "items": {"enum": ["EMAIL_VERIFICATION", "MFA_ENROLMENT", "SIGN_IN", "CANONICAL_ACCOUNT"]}}
    token = {"type": "string", "description": "Opens the listed set-up steps only. It is not an access token."}
    return {
        "SignInAnswer": {"oneOf": [
            obj({"status": {"const": "AUTHENTICATED"}, "origin": ORIGIN, "tokens": ref("Session")}, ["status", "origin", "tokens"]),
            obj({"status": {"const": "MFA_REQUIRED"}, "origin": ORIGIN, "mfa_token": text,
                 "methods": {"type": ["array", "null"], "items": text}, "delivery_queued": {"type": "boolean"}},
                ["status", "origin", "mfa_token", "methods", "delivery_queued"]),
            obj({"status": {"enum": ["SETUP_REQUIRED", "SIGN_IN_REQUIRED"]}, "origin": ORIGIN, "setup_token": token,
                 "expires_at": when, "required": steps}, ["status", "origin", "required"]),
        ]},
        "FactorEnrolment": {"type": "object", "description": "The new second factor, shown once. An authenticator app reads `secret`.", "properties": {"secret": text}},
        "FactorConfirmed": obj({"recovery_codes": {"type": ["array", "null"], "items": text}, "required": steps}, ["recovery_codes", "required"]),
        "CodeSent": {"type": "object", "properties": {"challenge_id": UUID, "expires_at": when}},
        "StepUp": obj({"verified": {"const": True}, "origin": ORIGIN}, ["verified", "origin"]),
        "IdentityLinked": obj({"status": {"const": "LINKED"}, "origin": ORIGIN}, ["status", "origin"]),
        "WorkspaceSource": obj({"origin": ORIGIN, "organisation_id": UUID, "name": text, "role": {"enum": ["OWNER", "REPRESENTATIVE", "STAFF"]},
                                "verified": {"type": "boolean"}, "workspace_id": UUID}, ["origin", "name", "role", "verified"]),
        "PropertySource": obj({"origin": ORIGIN, "source_property_id": UUID, "property_id": UUID, "name": text}, ["origin", "source_property_id"]),
    }


def sign_in_paths():
    text = {"type": "string"}
    secret = {"type": "string", "writeOnly": True}
    boolean = {"type": "boolean"}
    answer = ref("SignInAnswer")
    login = {"email": text, "password": secret}
    code = {"mfa_token": secret, "method": {"enum": ["TOTP", "RECOVERY_CODE", "SMS", "EMAIL"]}, "code": secret}
    setup = {"setup_token": secret}
    done = {"type": "object"}
    commands = {
        "register": ("registerIdentity", answer, obj({"origin": ORIGIN, **login, "display_name": text, "phone": text, "locale": text, "organisation_name": text}, ["origin", "email", "password", "display_name"]), False,
                     "Registers one personal (OWNER) or company (BUSINESS) identity. A company also sends organisation_name."),
        "login": ("signIn", answer, obj({"origin": ORIGIN, **login}, login), False,
                  "One form for both identities. Send origin only when the person chose one."),
        "mfa/send": ("sendSignInCode", done, obj({"mfa_token": secret, "method": text}, ["mfa_token", "method"]), False, "Sends a personal sign-in code by the chosen channel."),
        "mfa/verify": ("verifySignInCode", answer, obj({**code, "create_account": boolean}, code), False, "Set create_account when the person agrees to a new canonical account."),
        "setup/email/send": ("sendSetupEmailCode", ref("CodeSent"), obj(setup, setup), False, "Sends the code that verifies a personal email address."),
        "setup/email/confirm": ("confirmSetupEmail", done, obj({**setup, "challenge_id": UUID, "code": secret}, ["setup_token", "challenge_id", "code"]), False, "Verifies the email address."),
        "setup/mfa/start": ("startSetupFactor", ref("FactorEnrolment"), obj({**setup, "password": secret, "kind": text, "phone": text}, setup), False, "A company identity repeats its password."),
        "setup/mfa/confirm": ("confirmSetupFactor", ref("FactorConfirmed"), obj({**setup, "code": secret}, ["setup_token", "code"]), False, "The recovery codes are shown once."),
        "setup/complete": ("completeSetup", answer, obj({**setup, "create_account": boolean}, setup), False, "Ends set-up. The person signs in again if the session has no second factor yet."),
        "password/forgot": ("requestPasswordReset", done, obj({"origin": ORIGIN, "email": text, "phone": text}), False, "Personal identities only. A company identity answers RECOVERY_UNAVAILABLE."),
        "password/reset": ("resetPassword", done, obj({"origin": ORIGIN, "challenge_id": UUID, "code": secret, "new_password": secret}, ["challenge_id", "code", "new_password"]), False, "Personal identities only."),
        "password/change": ("changePassword", done, obj({"current_password": secret, "new_password": secret}, ["current_password", "new_password"]), True, "Changes the password of the identity behind the selected workspace."),
        "step-up/challenge": ("startStepUp", done, obj({"method": text}), True, "Sends or prepares a second factor for the identity behind the selected workspace."),
        "step-up": ("stepUp", ref("StepUp"), obj({"method": text, "password": secret, "code": secret, "challenge_id": UUID}), True,
                    "Repeats the second factor of the identity behind the selected workspace. A personal factor never counts for a company, nor the reverse."),
        "identities/login": ("startIdentityLink", answer, obj({"origin": ORIGIN, **login}, ["origin", *login]), True, "Starts linking the person's other identity."),
        "identities/verify": ("linkIdentity", ref("IdentityLinked"), obj({**code, "consent": {"const": True}}, [*code, "consent"]), True, "Links it after its own second factor. The first identity needs a recent second factor too."),
        "invitations/accept": ("acceptCompanyInvitation", done, obj({"invitation_token": secret, "password": secret, "display_name": text}, ["invitation_token"]), None,
                               "Joins a company with the signed-in company identity, or activates a new one that then signs in."),
    }
    paths = {}
    for action, (name, result, body, auth, note) in commands.items():
        spec = operation(name, result, body, auth=bool(auth))
        if auth is None:
            spec["security"] = [{}, {"canonicalUser": []}]
        spec["description"] = note
        if action == "setup/mfa/start":
            spec["responses"]["201"] = spec["responses"].pop("200")
        spec["responses"]["422"] = {"description": "A code, token or value is not acceptable"}
        spec["responses"]["429"] = {"description": "Too many attempts; see Retry-After"}
        paths["/auth/" + action] = {"post": spec}
    return paths


def professional_work_paths():
    """The appointments, projects, approvals and sale rooms of each origin,
    with its own request and answer, for the selected canonical workspace."""
    documents = {"personal": ("/api/v1/owner/", ("individual-owner-domain.yaml", "individual-owner.yaml")),
                 "business": ("/api/v1/business/", ("business-operations.yaml",))}
    loaded, paths = {}, {}
    for line in WORK.read_text(encoding="utf-8").split():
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
