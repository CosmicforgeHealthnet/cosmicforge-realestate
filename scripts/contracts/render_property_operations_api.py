"""Render the published canonical Property Operations endpoints."""
import argparse
import json
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
SPEC = ROOT / "contracts/public/openapi/property-operations.v1.yaml"
OWNER = "INDIVIDUAL"
BUSINESS = "BUSINESS"
UUID = {"type": "string", "format": "uuid"}
ORIGIN = {"type": "string", "enum": ["OWNER", "BUSINESS"]}
PREFIX = "/api/v1/property-operations"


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
        "/workspaces/import-origin": {"post": operation("importVerifiedWorkspace", ref("Workspace"), obj({"origin": ORIGIN}, ["origin"]))},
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
    return {
        "openapi": "3.1.0",
        "info": {"title": "CosmicForge Property Operations API", "version": "1.1.0",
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
