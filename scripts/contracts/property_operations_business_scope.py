#!/usr/bin/env python3
"""Business property scope review. Uses pinned source contracts and Go code.

Run python -B -X utf8 scripts/contracts/property_operations_business_scope.py
or add --check to verify the generated JSON.
"""
import argparse
import collections
import io
import json
from pathlib import Path
import re
import subprocess
import zipfile

from discover_property_operations import BASELINE, BUSINESS, BUSINESS_INVENTORY, OUT, ROOT, checked, lines_json

SPEC = "contracts/public/openapi/business-operations.yaml"
SOURCE = f"services/{BUSINESS}/internal/http/"
AUTH = f"services/{BUSINESS}/internal/auth/"
PUBLIC = "/api/v1/business/"
DEST = OUT / "business-property-scope.json"
IDS = {"property_id", "property_ids", "source_properties", "target_properties", "node_property_id"}
SELECTORS = {"scope_id", "scope_kind", "parent_id", "subject_id", "branch_id", "node_id", "inventory_node_id"}
GO_FUNCTION = re.compile(r"^func (?:\([^\n)]*\) )?(\w+)(?:\[[^\]]+\])?\(", re.M)
QUERY = re.compile(r'(?:\.Get\(|queryCommercialID\(r,\s*)"property_id"\)')
CALL = re.compile(r"(?<![\w.])(?:h\.)?(\w+)(?:\[[\w.]+\])?\(")
# The original generic catalogue's first-by-suffix lookup collides with
# these internal service registrations. Resolve public receivers explicitly.
PUBLIC_HANDLERS = {
    ("POST", "reviews"): "reviewRecord",
    ("GET", "reservations/{id}"): "reservationGet",
    ("POST", "professional-appointments/{id}/findings"): "opsProfessionalFindingCreate",
}


def snapshot():
    contents = subprocess.check_output(
        ["git", "archive", "--format=zip", BASELINE, "--", SPEC, BUSINESS_INVENTORY, SOURCE, AUTH], cwd=ROOT)
    with zipfile.ZipFile(io.BytesIO(contents)) as archive:
        return {name: archive.read(name).decode("utf-8-sig").replace("\r\n", "\n") for name in archive.namelist()
                if name in {SPEC, BUSINESS_INVENTORY} or name.endswith(".go") and not name.endswith("_test.go")}


def fields(doc, node, key="", seen=()):
    if not isinstance(node, dict):
        return
    ref = node.get("$ref")
    if ref and ref not in seen:
        schema = doc
        for part in ref.removeprefix("#/").split("/"):
            schema = schema[part]
        yield from fields(doc, schema, key, seen + (ref,))
    for name, child in node.get("properties", {}).items():
        label = f"{key}.{name}" if key else name
        if name in IDS | SELECTORS:
            yield name, label
        yield from fields(doc, child, label, seen)
    for branch in ("allOf", "anyOf", "oneOf"):
        for sub in node.get(branch, []):
            yield from fields(doc, sub, key, seen)
    yield from fields(doc, node.get("items"), key+"[]", seen)
    yield from fields(doc, node.get("additionalProperties"), key+".*", seen)


def functions(files):
    funcs = collections.defaultdict(list)
    for file, text in files.items():
        if not file.startswith((AUTH, SOURCE)):
            continue
        definitions = list(GO_FUNCTION.finditer(text))
        for i, match in enumerate(definitions):
            end = definitions[i+1].start() if i+1 < len(definitions) else len(text)
            code = text[match.start():end].split("\n}", 1)[0]
            line = text[:match.start()].count("\n") + 1
            funcs[("auth." if file.startswith(AUTH) else "") + match[1]].append((file, line, code))
    # Ambiguous receiver names cannot establish an authorization check.
    return {name: entries[0] for name, entries in funcs.items() if len(entries) == 1}


def query_sites(funcs, name):
    """Literal query evidence reachable through at most two local calls."""
    frontier, seen, sites = {name}, set(), set()
    for _ in range(3):
        more = set()
        for candidate in frontier - seen:
            if candidate not in funcs:
                continue
            seen.add(candidate)
            file, line, code = funcs[candidate]
            for i, source in enumerate(code.splitlines()):
                if QUERY.search(source):
                    sites.add(f"{file}:{line+i}")
            more.update(CALL.findall(code))
        frontier = more
    return sorted(sites)


def classify(path, method, params, names, query, evidence):
    if path.split("/")[0] in {"account", "auth", "devices", "memberships", "sessions", "partner"} or path == "staff/invitations/accept":
        return "ORIGIN_CREDENTIAL_ONLY"
    if path == "properties/{id}" and method == "GET":
        return "EXACT_DETAIL"
    if params:
        return "PROPERTY_PATH"
    if names and (query or evidence):
        return "QUERY_AND_BODY"
    if names:
        return "PROPERTY_BODY"
    if query or evidence:
        return "PROPERTY_QUERY"
    if "{" in path:
        return "RELATED_ID"
    return "OTHER_SCOPE_REVIEW"


def registered(item, rel, method):
    """Expand anonymous wrappers and loops in the original registrations."""
    if item["source"].startswith("internal/auth/"):
        return "auth." + item["handler"]
    if item["handler"]:
        return PUBLIC_HANDLERS.get((method, rel), item["handler"])
    root = rel.split("/")[0]
    special = {"roles": "writeRole", "approval-policies": "writePolicy", "staff": "finishHandover",
               "imports": "importControl", "inventory-nodes": "inventoryReferenceList"}
    if root in special:
        return special[root]
    if root in {"regions", "branches", "departments", "teams"}:
        if method == "GET":
            return "getHierarchy" if rel.endswith("/{id}") else "listHierarchy"
        return "writeHierarchy"
    if root in {"portfolios", "developments", "development-phases", "parcels", "properties", "buildings",
                "blocks", "floors", "units", "room-types", "rooms", "facilities", "common-areas", "assets"}:
        if method == "GET":
            return "inventoryGet" if rel.endswith("/{id}") else "inventoryList"
        return "inventoryUpdate" if method == "PATCH" else "inventoryCreate"
    raise ValueError(f"unresolved handler {method} {rel}")


def generate():
    data = snapshot()
    spec = json.loads(data[SPEC])
    index = json.loads(data[BUSINESS_INVENTORY])["routes"]
    funcs = functions(data)
    entries = []
    for item in sorted(index, key=lambda x: (x["path"], x["method"])):
        method, path = item["method"], item["path"]
        if not path.startswith(PUBLIC):
            continue
        rel = path.removeprefix(PUBLIC)
        op = spec["paths"][path][method.lower()]
        schema = op.get("requestBody", {}).get("content", {}).get("application/json", {}).get("schema", {})
        inputs = set(fields(spec, schema))
        body = sorted(name for k, name in inputs if k in IDS)
        indirect = sorted(name for k, name in inputs if k in SELECTORS)
        query = [p for p in op["parameters"] if p["in"] == "query" and p["name"] in IDS]
        params = re.findall(r"(?:^|/)properties/\{(\w+)\}", rel)
        handler = registered(item, rel, method)
        checked(handler in funcs, f"unresolved source for {method} {path}: {handler}")
        hits = query_sites(funcs, handler)
        bucket = classify(rel, method, params, body, query, hits)
        entry = {
            "method": method, "path": path, "operation_id": op["operationId"],
            "review_class": bucket, "source_permission": op["x-permission"],
            "step_up": op["x-step-up"], "handler": handler or None,
        }
        if handler in funcs:
            file, line, _ = funcs[handler]
            entry["definition"] = f"{file}:{line}"
        if (method, rel) in PUBLIC_HANDLERS:
            entry["internal_suffix_collision"] = item["handler"]
        if params:
            entry["property_path_parameters"] = params
        if query:
            entry["property_queries"] = {p["name"]: bool(p.get("required")) for p in query}
        if hits:
            entry["query_candidate_sites"] = hits
        if body:
            entry["property_body_fields"] = body
        if indirect:
            entry["other_scope_fields"] = indirect
        entries.append(entry)
    checked(len(entries) == len({row["operation_id"] for row in entries}) == 1082, "Business public inventory drift")
    return {
        "source_sha": BASELINE,
        "inputs": [SPEC, BUSINESS_INVENTORY, SOURCE, AUTH],
        "scope": "Business public origin only. The business-operations prefix uses the same handler. Internal and partner identities must remain separate.",
        "limitations": [
            "Candidate review classes are not a grant, proof of access or test result. Exact detail requires a fresh workspace grant and a unique Business source alias.",
            "A query boolean means OpenAPI requiredness. Source sites are literal property_id lookups from the handler or up to two local calls. These can miss dynamic names and do not prove execution on every branch.",
            "Body selectors resolve declared request schemas. Loose object attributes, related resources and nested owner-specific checks still require handler and transaction review.",
            "Validate all supplied selectors against one authorized resource set before translation. Reject repeated query keys, source ID substitution, unexpected property fields and unverified related resources.",
            "Tenant capabilities, role, delegation, MFA, approval, idempotency and audit checks continue to apply inside the original handler.",
        ],
        "classes": dict(collections.Counter(row["review_class"] for row in entries)),
        "counts": {key: sum(key in row for row in entries) for key in ["definition", "property_path_parameters",
                   "property_queries", "query_candidate_sites", "property_body_fields", "other_scope_fields", "internal_suffix_collision"]},
        "operations": entries,
    }


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--check", action="store_true")
    args = parser.parse_args()
    data = generate()
    payload = lines_json(data)
    if args.check:
        checked(DEST.read_text(encoding="utf-8") == payload, f"stale {DEST.name}")
    else:
        DEST.parent.mkdir(parents=True, exist_ok=True)
        DEST.write_text(payload, encoding="utf-8", newline="\n")
    print(len(data["operations"]), data["classes"], data["counts"])


if __name__ == "__main__":
    main()
