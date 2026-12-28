"""Verify Provider subscriptions, published schemas and sweep bounds from source."""
import argparse
from hashlib import sha256
import json
from pathlib import Path
import re


ROOT = Path(__file__).resolve().parents[2]
DOC = ROOT / "docs/implementation/vendor-artisan"
SERVICE = ROOT / "services/artisan-service"
if not SERVICE.exists():
    SERVICE = ROOT / "services/vendor-artisan-service"
SRC = SERVICE / "internal/usecases"
OUT = DOC / "operations-controls.md"
OWNER = ROOT / "services/property-operations-service/origins/owner/internal/usecases"
CUSTOMER = ROOT / "services/marketplace-service/internal/customer"
SUBJECT = re.compile(r'"([a-z][a-z._0-9]+\.v1)"')


def read(path):
    return path.read_text(encoding="utf-8")


def require(condition, detail):
    if not condition:
        raise ValueError(detail)


def named(text, name):
    match = re.search(rf'\b{name}\s*=\s*"([^"]+)"', text)
    require(match, f"Missing constant {name}")
    return match[1]


def topics(text, name):
    match = re.search(rf'\b{name}\s*(?:=\s*(?:\[\]string)?|:)\s*\{{([^}}]*)\}}', text)
    require(match, f"Missing subject list {name}")
    result = SUBJECT.findall(match[1])
    require(result and len(result) == len(set(result)), f"Invalid subjects for {name}")
    return result


def subscriptions(src):
    data = "\n".join(src.values())
    setup = src["artisan.go"].split("Consumers: func", 1)[1].split("Sweep:", 1)[0]
    require(setup.count("rt.Consume") == 6, "Review newly registered consumers")
    rows = []
    for area, producer, key, var, handler in [
        ("verification", "VerificationService", "VerificationConsumer", "verificationSignals", "VerificationHandler"),
        ("media", "MediaDocumentService", "MediaConsumer", "mediaSignals", "MediaHandler"),
        ("admin", "AdminService", "FinancialPolicyConsumer", "FinancialPolicyEvent", "FinancialPolicyHandler"),
        ("owner", "IndividualOwnerService", "OwnerConsumer", "OwnerEvents", "OwnerHandler"),
    ]:
        marker = f'"{area}", platform.{producer}, {key}, '
        line = next((line for line in setup.splitlines() if marker in line), "")
        require(var in line and handler in line, f"Verify consumer wiring for {producer}")
        values = [named(data, var)] if area == "admin" else topics(data, var)
        rows.extend((area, producer, named(data, key), event, handler) for event in values)
    business = next((line for line in setup.splitlines() if "rt.ConsumeBusiness" in line), "")
    require("Consumer," in business and "s.onBusiness" in business, "Missing Business consumer")
    for event in SUBJECT.findall(business):
        rows.append(("business_operations", "BusinessOperationsService", named(data, "Consumer"), event, "onBusiness"))
    require('range paymentSignals' in setup and
            '"finance", platform.PaymentService, durable, []string{subject}, PaymentHandler' in setup,
            "Payment signal registration changed")
    pairs = re.findall(r'"(finance\.[a-z._0-9]+\.v1)":\s*"([^"]+)"', src["payment_signals.go"])
    require(pairs and len({d for _, d in pairs}) == len(pairs), "Payment durable collision")
    rows.extend(("finance", "PaymentService", durable, event, "PaymentHandler") for event, durable in pairs)
    return sorted(rows)


def verify_subscriptions(rows, tests, broker):
    fixture = tests.split("var providerSubscribedTypes =", 1)[1].split("\n}", 1)[0]
    coverage = [(area, event) for area, values in re.findall(r'"(\w+)":\s*\{([^}]*)\}', fixture)
                for event in SUBJECT.findall(values)]
    actual = [(area, event) for area, _, _, event, _ in rows]
    require(len(actual) == len(set(actual)) and sorted(coverage) == sorted(actual),
            "Provider quarantine test must cover each subscription exactly once")
    block = broker.split('user: "artisan-service"', 1)[1].split('user: "', 1)[0]
    require('"realestate.artisan.>"' in block, "Missing producer publication ACL")
    for area, _, durable, event, _ in rows:
        suffix = f"REALESTATE_{area.upper()}.{durable}"
        for operation in ("API.CONSUMER.CREATE", "API.CONSUMER.INFO", "API.CONSUMER.MSG.NEXT", "ACK"):
            if operation == "API.CONSUMER.CREATE" and sum(r[2] == durable for r in rows) == 1:
                require(f'"$JS.{operation}.{suffix}.realestate.{event}"' in block, f"Missing subject permission for {durable}")
                continue
            fragment = f'"$JS.{operation}.{suffix}' + ('.>"' if operation == "ACK" else '"')
            require(fragment in block, f"Missing broker permission {operation} for {durable}")
    registered = set(re.findall(r'"\$JS\.API\.CONSUMER\.INFO\.REALESTATE_\w+\.([^"]+)"', block))
    require(registered == {d for _, _, d, _, _ in rows}, "Unexpected or missing durable broker permission")


def published(src):
    schemas = {}
    baseline = json.loads(read(DOC / "legacy-contracts.json"))["sha256"]["events"]
    require(len(baseline) == 6, "Check the six legacy event contracts")
    for path in sorted((ROOT / "contracts/events/artisans").glob("*.schema.json")):
        doc = json.loads(read(path))
        name = path.name.removesuffix(".schema.json")
        spec = doc["properties"]
        require(spec["producer"]["const"] == "artisan-service" and spec["event_type"]["const"] == name and
                name.startswith("artisan.") and name.endswith(".v1"), f"Event identity mismatch {name}")
        fields = spec["payload"].get("properties", {})
        require(not any(re.search(r"(?:password|otp|token|phone|address|bank|secret|email|raw_document)", key)
                        for key in fields), f"Review sensitive payload keys for {name}")
        if path.name in baseline:
            data = json.dumps(doc, sort_keys=True, separators=(",", ":"), ensure_ascii=False)
            require(sha256(data.encode()).hexdigest() == baseline[path.name], f"Legacy contract changed {name}")
        schemas[name] = (path.name in baseline, spec["aggregate_type"]["const"], sorted(fields))
    require(set(baseline) <= {name + ".schema.json" for name in schemas}, "Missing legacy schema")
    names = {event for event in SUBJECT.findall("\n".join(src.values())) if event.startswith("artisan.")}
    require('+".account.registered.v1"' in read(ROOT / "shared/go/domainkit/sign_in.go"), "Review account event composition")
    names.add("artisan.account.registered.v1")
    require(names == set(schemas), f"Schema and source disagree {sorted(names ^ set(schemas))}")
    consumers = {}
    for file, label, consumer in [
        (OWNER / "consumers.go", "ConsumerArtisan", "Owner"),
        (CUSTOMER / "commitments.go", "commerceEvents", "Marketplace commerce"),
        (CUSTOMER / "appointment_alerts.go", "appointmentTopics", "Marketplace alerts"),
    ]:
        for event in topics(read(file), label):
            require(event in schemas, f"Unregistered consumed event {event}")
            consumers.setdefault(event, []).append(consumer)
    return schemas, consumers


def sweeps(src):
    steps = re.findall(r'\{"(\w+)", s\.(\w+)\}', src["email_access.go"])
    require(steps and len({name for name, _ in steps}) == len(steps), "Duplicate or missing sweep step")
    methods = {}
    for file, text in src.items():
        for match in re.finditer(r'^func \(\w+ \*svc\) (\w+)\(.*?(?=^\}|^func )', text, re.S | re.M):
            methods[match[1]] = file, match[0]
    for name, method in steps:
        require(name == method and method in methods, f"Unverified sweep {name}")
        file, body = methods[method]
        # Dispatchers delegate work to a second level.
        helpers = {"sweep": ["expireCredentials", "reconcileWorkReports"],
                   "sweepClaims": ["sweepClaimPayments", "sweepInsurerDecisions"],
                   "sweepNotices": ["queueRenewals", "deliverNotices"]}
        for called in helpers.get(method, []):
            require("s." + called + "(" in body, f"Check delegated sweep {called}")
            delegate = methods[called][1]
            if called == "queueRenewals":
                batch = re.search(r"batch := make\(\[\]ids.ID, ([1-9]\d*)\)", delegate)
                bound = "LIMIT cardinality($1::uuid[])"
                require(batch and bound in delegate and "`, batch)" in delegate, "Unbounded queueRenewals")
                delegate = delegate.replace(bound, "LIMIT " + batch[1])
            body += delegate
        limits = sorted(set(re.findall(r"(?i)\blimit\s+([0-9$]+)", body)))
        require(limits, f"Missing batch limit for {name}")
        for statement in re.findall(r'[`"]((?:UPDATE |DELETE FROM )\w+ [^`"]+)[`"]', body):
            if "WHERE" in statement and "LIMIT" not in statement:
                require(re.search(r"WHERE[\s\S]*\$[1-9]", statement), f"Unbounded cleanup in {name}")
        yield name, file, limits, "SKIP LOCKED" in body


def render(check_inventory=True):
    src = {p.name: read(p) for p in sorted(SRC.glob("*.go")) if not p.name.endswith("_test.go")}
    rows = subscriptions(src)
    verify_subscriptions(rows, read(SERVICE / "tests/integration/provider_operations_test.go"),
                         read(ROOT / "infrastructure/docker/staging/broker.conf"))
    schemas, consumers = published(src)
    steps = list(sweeps(src))
    if check_inventory:
        inventory = json.loads(read(DOC.parent / "vendor-artisan-inventory.json"))
        require(sorted(schemas) == sorted(inventory["event_schemas"]), "Refresh event inventory")
        require(sorted({r[2] for r in rows}) == sorted(inventory["durable_consumers"]), "Refresh consumer inventory")
        require(sorted(s[0] for s in steps) == sorted(inventory["sweep_calls"]), "Refresh sweep inventory")
    body = ["# Provider delivery controls", "",
            "Generated by `python scripts/ci/provider_operations.py`. Use `--check` after regenerating the API and worker inventory. "
            "The [recovery procedure](operation-recovery.md) explains the transaction, replay authority, broker permissions and failure queues.", "",
            "## Inbound subjects", "",
            f"{len(rows)} subjects use {len(set(r[2] for r in rows))} durable consumers. Every row is checked against the staging broker and the foreign-publication fixture. "
            "Names omit the configured subject prefix. Business uses the additional business namespace.", "",
            "| Publisher | Subject | Durable | Handler |", "|---|---|---|---|"]
    for area, service, durable, event, handler in rows:
        name = "business." + event if area == "business_operations" else event
        body.append(f"| {service} | {name} | {durable} | {handler} |")
    body.extend(["", "## Published events", "",
                 f"All {len(schemas)} contracts retain the artisan-service publisher. The six baseline schemas are fingerprinted. "
                 "The consumer column identifies direct Owner and Marketplace subscriptions. A dash means neither subscribes directly. "
                 "Provider workers can also read their own outbox or perform signed reconciliation.", "",
                 "| Schema | Aggregate | Consumer | Declared payload fields |", "|---|---|---|---|"])
    for name, (legacy, aggregate, fields) in schemas.items():
        link = f"[{name}](../../../contracts/events/artisans/{name}.schema.json)"
        body.append(f"| {link}{' (legacy)' if legacy else ''} | {aggregate} | {', '.join(consumers.get(name, [])) or '-'} | {', '.join(fields)} |")
    seconds = re.search(r"SweepEvery:\s*(\d+) \* time.Second", src["artisan.go"])[1]
    body.extend(["", "## Scheduled work", "",
                 f"The sweep holds one session advisory lock. The {len(steps)} named operations are eligible at startup and every {seconds} seconds. "
                 "Limits are SQL selection sizes found in each method and its named delegates. They are not overall throughput estimates. "
                 "An operation without SKIP LOCKED still shares the sweep lease. Observation names are stable across runs.", "",
                 "| Observation | SQL limits | Uses SKIP LOCKED |", "|---|---|---|"])
    for name, file, limits, skip in steps:
        link = (SRC / file).relative_to(ROOT).as_posix()
        body.append(f"| [{name}](../../../{link}) | {', '.join(limits)} | {'Yes' if skip else 'No'} |")
    return "\n".join(body) + "\n"


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--check", action="store_true")
    args = parser.parse_args()
    result = render(args.check)
    if args.check:
        require(OUT.exists() and read(OUT) == result, "Run python scripts/ci/provider_operations.py")
    else:
        OUT.write_text(result, encoding="utf-8", newline="\n")
    print("Provider delivery controls verified")
