'''Check Provider contract safeguards and the live-schema catalogue without a running stack.'''
import json
from pathlib import Path
import re
import sys

from provider_operations import DOC, ROOT, SERVICE, SRC, read, require

sys.path.insert(0, str(ROOT / "scripts/contracts"))
import account_links  # noqa: E402
import account_recovery  # noqa: E402
from render_provider_operations import routes  # noqa: E402


# Never make issued credentials replayable merely to meet an API shape.
# These endpoints use challenge consumption, session rotation/revocation
# or an authorized, read-only scoped lookup.
OPTIONAL_KEYS = {
    "POST /auth/email-change", "POST /auth/email-change/verify",
    "POST /auth/register", "POST /auth/login", "POST /auth/logout", "POST /auth/logout-all",
    "POST /auth/contact", "POST /auth/contact/verify",
    "POST /auth/otp/request", "POST /auth/otp/verify",
    "POST /auth/recovery", "POST /auth/recovery/verify",
    *account_recovery.OPERATIONS, *account_links.UNKEYED,
    "POST /auth/refresh", "DELETE /auth/sessions/{id}",
    "POST /auth/step-up/request", "POST /auth/step-up/verify",
    "POST /vendor-artisan/admin/listings/{id}/document",
    "POST /vendor-artisan/project-supply/evidence",
    "POST /vendor-artisan/project-supply/contracts/{id}/payables",
    # The Media call is keyed by the previously authorized upload UUID.
    "POST /workspaces/{id}/verification-uploads/{media_id}/complete",
}
NO_ACTOR = {"POST /auth/" + path for path in (
    "login", "refresh", "register", "otp/request", "otp/verify", "recovery", "recovery/verify",
)} | set(account_recovery.OPERATIONS)


def operations(doc, prefix):
    return {verb.upper() + " " + url[len(prefix):]: details
            for url, methods in doc["paths"].items() if url.startswith(prefix + "/")
            for verb, details in methods.items()}


def validate_operation(name, operation, internal):
    security = [{"serviceToken": []}] if internal else ([] if name in NO_ACTOR else [{"bearerAuth": []}])
    require(operation.get("security") == security, f"Unexpected caller contract on {name}")
    responses = operation.get("responses", {})
    require(set(responses) & {"200", "201", "202", "204"}, f"Missing success status on {name}")
    if not internal:
        require("default" in responses, f"Missing platform error contract on {name}")
    if name.startswith("GET "):
        return
    keys = [p for p in operation.get("parameters", [])
            if p.get("in") == "header" and p.get("name") == "Idempotency-Key"]
    require(len(keys) == 1 and keys[0].get("required") is (name not in OPTIONAL_KEYS),
            f"Review idempotency policy on {name}")


def check_routes():
    src = {p.name: read(p) for p in sorted(SRC.glob("*.go")) if not p.name.endswith("_test.go")}
    ids, seen = set(), set()
    for internal in (False, True):
        file = "internal/openapi/artisan-service-domain.yaml" if internal else "public/openapi/artisan.yaml"
        doc = json.loads(read(ROOT / "contracts" / file))
        registered = routes(src, internal)
        group = operations(doc, "/internal/v1" if internal else "/api/v1/vendor-artisan")
        require(set(group) == set(registered), f"Registration drift in {file}")
        if not internal:
            legacy = operations(doc, "/api/v1/artisan")
            require(set(group) == set(legacy), "Gateway aliases have different operations")
        for name, op in group.items():
            validate_operation(name, op, internal)
            require((registered[name][0] == "Public") == (name in NO_ACTOR), f"Check authorization on {name}")
            seen.add(name)
            for item in ([op] if internal else [op, legacy[name]]):
                ident = item.get("operationId")
                require(ident and ident not in ids, f"Missing or duplicate operationId on {name}")
                ids.add(ident)
            if not internal:
                keys = set(op) | set(legacy[name])
                require(all(op.get(k) == legacy[name].get(k) for k in keys - {"operationId"}),
                        f"Different contracts on gateway aliases for {name}")
        print(f"{file}: {len(group)} methods, {sum(not k.startswith('GET ') for k in group)} non-GET")
    require((OPTIONAL_KEYS | NO_ACTOR) <= seen, "Obsolete command exceptions")
    require('IdempotencyKey: "provider-verification-complete:" + ref.ID.String()' in
            read(SRC / "workspace_verification_uploads.go"), "Verify stable Media completion key")


def check_catalogue(catalogue, migrations):
    # The companion TestProviderDatabaseCatalogue compares the entire file
    # to pg_catalog. Do not infer the final table layout from SQL fragments.
    tables = {block.splitlines()[0]: block.splitlines()
              for block in catalogue.split("\n## ")[1:]
              if block.splitlines()[2].startswith("Table.")}
    require(tables, "Catalogue has no application tables")
    money = clocks = 0
    for table, lines in tables.items():
        require(any("PRIMARY KEY" in line for line in lines), f"{table} missing primary key")
        for field in lines[4].split(", "):
            name, kind = field.rstrip("?").split(" ", 1)
            label = f"{table}.{name}"
            if name == "id":
                require(kind == "uuid", f"Non-UUID business key {label}")
            if name.endswith("_minor"):
                require(kind in {"bigint", "integer"} or re.fullmatch(r"numeric\(\d+,0\)", kind),
                        f"Non-integral money column {label}")
                money += 1
            if name.endswith("_at"):
                require(kind == "timestamp with time zone", f"Unzoned timestamp {label}")
                clocks += 1
            if name in {"quantity", "qty"}:
                require(kind.startswith("numeric(") or kind in {"numeric", "integer", "bigint"},
                        f"Inexact quantity {label}")
            if name in {"status", "state"} and kind == "text":
                checked = any(re.search(rf"CHECK.*\b{name}\b", line) for line in lines)
                immutable = re.search(rf"\bBEFORE UPDATE OR DELETE ON {table}\b", migrations, re.I)
                require(checked or immutable, f"Unconstrained mutable state {label}")
        for line in lines[5:]:
            if "FOREIGN KEY" in line:
                target = re.search(r"REFERENCES (\w+)\(", line)
                require(target and target[1] in tables, f"Non-local foreign key on {table}")
    print(f"{len(tables)} tables, {money} integral amounts, {clocks} zoned timestamps")


def main():
    check_routes()
    catalog = read(DOC / "database-catalogue.md")
    files = sorted((SERVICE / "migrations").glob("[0-9]*.sql"))
    head = re.search(r"After migration (\d+)", catalog)
    require(head and files[-1].name.startswith(head[1] + "_"), "Refresh TestProviderDatabaseCatalogue")
    check_catalogue(catalog, "\n".join(read(file).split("-- +goose Down")[0] for file in files))


if __name__ == "__main__":
    main()
