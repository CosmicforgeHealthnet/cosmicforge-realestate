"""Cross-check Provider registrations and publish their caller and worker index."""
import account_links
import account_recovery
import argparse
import json
from pathlib import Path
import re

ROOT = Path(__file__).resolve().parents[2]
SRC = ROOT / "services/vendor-artisan-service/internal/usecases"
DOC = ROOT / "docs/implementation"
OUT = DOC / "vendor-artisan/api-event-worker-inventory.md"


def read(path):
    return path.read_text(encoding="utf-8")


def ref(path, label):
    return f"[{label}](../../../{path.relative_to(ROOT).as_posix()})"


def routes(sources, internal):
    main = sources["artisan.go"]
    result = {}
    if internal:
        text = main.split("Internal: func(r chi.Router) {", 1)[1].split("Consumers:", 1)[0]
        scope = "service"
    else:
        text = main.split("Public: func(r chi.Router) {", 1)[1].split("InternalCallers:", 1)[0]
        scope = "Public"
        for op in ("POST /auth/register", "POST /auth/login", "POST /auth/refresh", "POST /auth/logout", "GET /me", "POST /auth/contact", "POST /auth/contact/verify"):
            verb, path = op.split()
            runtime = read(ROOT / "shared/go/domainkit/runtime.go")
            if f'r.{verb.title()}("{path}",' not in runtime:
                raise ValueError(f"Check shared account route {op}")
            result[op] = ("Account" if op in ("GET /me", "POST /auth/logout", "POST /auth/contact", "POST /auth/contact/verify") else "Public", "Shared domain runtime")
        for op in account_recovery.OPERATIONS:
            result[op] = ("Public", "Shared domain runtime")
        for op in account_links.OPERATIONS:
            result[op] = ("Account", "Shared domain runtime")
    for line in text.splitlines():
        if "Actor: func(" in line:
            scope = "Account"
        if "s.requireArtisan" in line:
            scope = "Approved artisan"
        route = re.match(r'\s*r\.(Get|Put|Post|Delete|Patch)\("([^"]+)", (.*)\)$', line)
        if not route:
            continue
        op = route[1].upper() + " " + route[2]
        if op in result:
            raise ValueError(f"Duplicate route {op}")
        handler = route[3]
        func = re.search(r"\bs\.(\w+)", handler)[1]
        access = scope
        if internal:
            callers = handler
            if handler.startswith("communicationBuyer"):
                callers = sources["communications.go"].split("func communicationBuyer(", 1)[1].split("domainkit.RequireCaller(", 1)[1].split(")", 1)[0]
            elif handler == "s.internalSearch":
                callers = sources["profile.go"].split("func (s *svc) internalSearch(", 1)[1].split("domainkit.RequireCaller(", 1)[1].split("\n", 1)[0]
            access = ", ".join(sorted(set(re.findall(r"platform\.(\w+Service)\b", callers))))
            if not access:
                raise ValueError(f"Check signed caller set for {op}")
        result[op] = access, func
    return result


def render():
    data = json.loads(read(DOC / "vendor-artisan-inventory.json"))
    sources = {p.name: read(p) for p in sorted(SRC.glob("*.go")) if not p.name.endswith("_test.go")}
    methods = {}
    for filename, body in sources.items():
        for name in re.findall(r"func \(\w+ \*svc\) (\w+)\(", body):
            methods[name] = SRC / filename

    def method(name):
        return ref(methods[name], name) if name in methods else name

    out = ["# Provider operations, events and workers", "",
           "Generated from the registered methods, caller restrictions, migration inventory and OpenAPI. "
           "Account access requires an active domain session. Each handler applies further checks for workspace ownership, staff scope, verification or the underlying transaction. "
           "Signed service calls also require the correct audience and delegated actor where applicable.", ""]
    for internal in (False, True):
        group = routes(sources, internal)
        file = "internal/openapi/artisan-service-domain.yaml" if internal else "public/openapi/artisan.yaml"
        contract = ROOT / "contracts" / file
        paths = json.loads(read(contract))["paths"]
        prefix = "/internal/v1" if internal else "/api/v1/vendor-artisan"
        ops = {verb.upper() + " " + url[len(prefix):]: details for url, verbs in paths.items()
               if url.startswith(prefix + "/") for verb, details in verbs.items()}
        if set(group) != set(ops):
            raise ValueError(f"Registration drift in {file}: {sorted(set(group) ^ set(ops))}")
        label = "Internal" if internal else "Gateway"
        out.extend([f"## {label} operations", "",
                    f"{len(group)} methods under {prefix}. See {ref(contract, 'OpenAPI')} for parameters, requests and responses."])
        if not internal:
            out.append("The legacy /api/v1/artisan prefix uses the same handlers.")
        out.extend(["", "| Method and relative path | Access | Handler | Success | Idempotency header |",
                    "|---|---|---|---|---|"])
        for op, (access, handler) in sorted(group.items()):
            definition = ops[op]
            success = ", ".join(code for code in definition["responses"] if code.startswith("2"))
            header = "Absent"
            for param in definition.get("parameters", []):
                if "idempotency" in json.dumps(param).lower():
                    header = "Required" if param.get("required") else "Declared"
            out.append(f"| {op} | {access} | {method(handler)} | {success} | {header} |")
        out.append("")
    out.extend(["## Event schemas", "", "Use the schema links to inspect each version. The outbox persists a stable event ID. The consumer must acknowledge a duplicate without repeating its side effects.", ""])
    for name in data["event_schemas"]:
        out.append("- " + ref(ROOT / "contracts/events/artisans" / f"{name}.schema.json", name))
    interval = re.search(r"SweepEvery:\s*(\d+) \* time.Second", sources["artisan.go"])[1]
    out.extend(["", "## Worker", "", f"The shared worker takes the sweep lease every {interval} seconds. "
                "The linked functions own the selection limits, deadline tests, retry and reconciliation rules. "
                "The outbox and JetStream consumers run separately. Follow the [recovery instructions](../vendor-artisan-staging.md) before any replay.", "",
                "### Durable subscriptions", ""])
    out.extend("- " + name for name in data["durable_consumers"])
    out.extend(["", "### Sweep operations", "",
                "The Admin worker-observations endpoint reports each operation's attempts, failures, consecutive failures, last success, last failure and most recent duration in milliseconds. "
                "A successful attempt can leave a case waiting for its own retry. Check the source workflow before issuing any replay. "
                "A missing observation means the operation has no completed cycle on record.", ""])
    for name in data["sweep_calls"]:
        if name not in methods:
            raise ValueError(f"Missing sweep method {name}")
        out.append("- " + method(name))
    return "\n".join(out) + "\n"


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--check", action="store_true")
    args = parser.parse_args()
    body = render()
    if args.check:
        if not OUT.exists() or read(OUT) != body:
            raise SystemExit("Run python scripts/contracts/render_provider_operations.py")
    else:
        OUT.parent.mkdir(parents=True, exist_ok=True)
        OUT.write_text(body, encoding="utf-8", newline="\n")
