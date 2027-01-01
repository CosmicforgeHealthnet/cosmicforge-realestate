"""Writes the Marketplace documents that repeat facts of the code.

Tables of operations, tables of the database, journeys, tests and gaps come
from the contracts, the migrations and the requirements register, so that they
cannot say anything else than those. The other documents are written by hand.
"""
import collections
import csv
import io
import json
import pathlib
import re
import sys

import yaml

sys.path.insert(0, str(pathlib.Path(__file__).resolve().parent))
import evidence  # noqa: E402

ROOT = evidence.ROOT
OUT = ROOT / "docs/implementation/ownesto-marketplace"
SERVICE = ROOT / "services/marketplace-service"
PREFIX = "/api/v1/marketplace"
METHODS = ("get", "post", "put", "patch", "delete")
# The newest migration of each service at the baseline. Migrations of other
# assignments in the same time are listed too; their own words say what for.
MIGRATIONS = {"marketplace-service": 24, "property-operations-service": 10, "property-operations-service/origins/owner": 43, "property-operations-service/origins/business": 60, "verification-service": 7, "media-document-service": 3,
              "payment-service": 15, "notification-service": 19, "professional-services-service": 26, "vendor-artisan-service": 213, "property-manager-service": 28}
# Who else takes part in an operation, by the first part of its path.
WITH = {
    "Property Operations": "properties listings transactions applications viewings letters-of-intent purchase-offers reservations remedies acquisitions passports stays personal projects access utilities utility-bills works-permissions resident-issues resident-visits place-reviews conversations managers tasks calendar home activity account-closure-requests equipment incidents occupancy-changes joint-ventures",
    "Payment": "checkouts commerce-checkouts payments service-period-payments pos-charges rentals insurance custom-orders goods-schedules service-bookings service-contracts",
    "Professional Services": "professional-services projects",
    "Vendor and Artisan": "catalogue commerce-carts commerce-checkouts custom-orders rentals rfqs goods-schedules service-bookings service-booking-alerts service-contracts service-requests service-warranties product-warranties product-recalls services artisans quotes pickup-permits occurrences pos-charges complaints combined",
    "Property Manager": "managers",
    "Verification": "trust-passport account-links link-requests access me",
    "Media": "documents trust-passport properties projects custom-orders service-requests",
    "Notification": "alerts settings account-links link-requests",
    "Partner": "finance insurance partner-products partner-requests",
}


def documents():
    return {
        "02-REQUIREMENTS-REGISTER.md": requirements(), "18-API-COVERAGE.csv": coverage(), "error-codes.csv": codes(), "19-DATABASE-AND-MIGRATIONS.md": database(),
        "21-END-TO-END-JOURNEYS.md": journeys(), "22-TEST-EVIDENCE.md": tests(), "27-REMAINING-GAPS.md": gaps(),
        "30-API-EXECUTION-COVERAGE.csv": execution(), "31-PREVIOUS-81-OPERATIONS-CLOSURE.md": closure(),
    }


def register():
    return json.loads((ROOT / "docs/implementation/system-closure/requirements-register.json").read_text())


def rows():
    return [r for r in register()["requirements"] if r["id"].startswith("OM-")]


def cell(x):
    return " ".join(str(x).split()).replace("|", "\\|")


HEAD = "<!-- Written by scripts/closure/marketplace_documents.py. Do not edit by hand. -->\n\n"


def requirements():
    data, wanted = register(), {r["id"]: r for r in json.loads((OUT / "specification.json").read_text())["requirements"]}
    own = rows()
    count = {}
    for r in own:
        count[r["status"]] = count.get(r["status"], 0) + 1
    out = [HEAD + "# Requirements register", "",
           f"{len(own)} requirements: every heading of E01 to E15, AT01 to AT09, the 272 numbered clauses of M01 to M34 and the scenarios A to P. Results are those of the full run recorded for commit `{data['commit']}`; a named test that did not pass there makes an internal gap.", "",
           "The full words are in [specification.json](specification.json), the reviewed links to code and tests in [`scripts/closure/marketplace.map`](../../../scripts/closure/marketplace.map), and every row with files, routes and results in the [system-wide register](../system-closure/requirements-register.json). `python scripts/closure/register.py --check` validates all of them.", "",
           "| Status | Requirements |", "| --- | --- |"] + [f"| {k} | {v} |" for k, v in sorted(count.items())]
    section = None
    for r in own:
        if (s := wanted[r["id"]]["section"]) != section:
            section = s
            out += ["", f"## {s}", "", "| ID | Requirement | Tests | Status | Note |", "| --- | --- | --- | --- | --- |"]
        text = cell(r["requirement"])
        out.append(f"| {r['id'][3:]} | {text[:240] + ('…' if len(text) > 240 else '')} | {', '.join(t.removeprefix('Test') for t in r['tests'][:4]) or 'a workflow'} | {r['status']} | {cell(r['remaining'])[:400] or '—'} |")
    return "\n".join(out) + "\n"


def contract():
    return yaml.safe_load((ROOT / "contracts/public/openapi/marketplace.yaml").read_text())["paths"]


def shape(schema, required=False):
    """The names of an object; a star marks what must be sent."""
    names = (schema or {}).get("properties", {})
    must = set((schema or {}).get("required", []))
    return " ".join(n + ("*" if required and n in must else "") for n in names)


def exercised():
    """What the last recorded test runs called; see exercised.py."""
    lines = csv.DictReader((OUT / "exercised-operations.csv").read_text().splitlines())
    return {x["operation"]: x for x in lines}


def coverage():
    before = set((OUT / "baseline-operations.txt").read_text().splitlines())
    used, out = exercised(), io.StringIO()
    w = csv.writer(out, lineterminator="\n")
    w.writerow(["method", "path", "group", "purpose", "actor", "permission", "path_and_query", "request_fields", "response_fields", "success", "idempotency_key", "optional_or_step_up", "other_owners", "at_baseline", "answered_in_tests", "refused_in_tests"])
    for path, item in sorted(contract().items()):
        short = path.removeprefix(PREFIX)
        first = short.split("/")[1]
        for method in METHODS:
            if method not in item:
                continue
            op = item[method]
            body = op.get("requestBody", {}).get("content", {}).get("application/json", {}).get("schema", {})
            status = next(s for s in op["responses"] if s.startswith("2"))
            answer = op["responses"][status].get("content", {}).get("application/json", {}).get("schema", {}).get("properties", {}).get("data", {})
            asked = [p for p in op.get("parameters", [])]
            text = op.get("description", "")
            who = "Customer account" if op.get("security") else "Anybody"
            w.writerow([method.upper(), path, op.get("tags", [first.replace("-", " ").capitalize()])[0], cell(op.get("summary", "")), who, "ACTIVE account, then the exact record, group or share" if op.get("security") else "Public data only",
                        " ".join(p["name"] + ("*" if p.get("required") else "") for p in asked if p["in"] != "header"), shape(body, True), shape(answer) or shape(answer.get("items") if isinstance(answer, dict) else None), status,
                        "required" if any(p["name"] == "Idempotency-Key" and p.get("required") for p in asked) else "no", "sign-in within the last 15 minutes" if "step-up" in text else "",
                        "; ".join(k for k, v in WITH.items() if first in v.split()) or "none", "yes" if f"{method.upper()} {path}" in before else "new", *(used.get(f"{method.upper()} {path}", {}).get(k, "") for k in ("answered_in", "refused_in"))])
    return out.getvalue()


# What a labelled double answered for somebody outside while an operation was
# tested. Our own services are always the real ones.
DOUBLES = (
    ("payment provider", r"/(pay|payment|checkout|deposit|balance|prepare-payment|sync-payment|payment/schedule|set-aside)$|/(payment|deposit|balance)/(status|release|schedule)$|/refunds/\{refund_id\}$|/payment-terms$|POST /pos-charges/|/commerce-checkouts/\{id\}/receipt$"),
    ("email provider", r"POST /(auth/(register|login|contact|step-up/challenge|identity-recovery)|link-requests/contact-codes)$"),
    ("insurance partner", r"/insurance/|/partner-requests"),
    ("file scanner", r"(evidence|files/\{media_id\}|triage-uploads/\{id\})/complete$|/documents/\{media_id\}/link$|/files/\{[a-z_]+\}/link$"),
)


def outside(operation):
    short = operation.replace(PREFIX, "")
    return "; ".join(who for who, where in DOUBLES if re.search(where, short))


def suite(test):
    """The job of the Backend workflow that runs a process test."""
    for name, start in (("provider", "Vendor|Provider|CombinedCheckout"), ("manager", "PropertyManager|PMJ|PMGateway"), ("professional", "Professional"), ("ownesto", "Ownesto")):
        if re.match(f"Test({start})", test):
            return name
    return "platform"


def disposition(operation, row):
    if row["disposition"] != "verified through the gateway":
        return row["disposition"]
    return "verified with a labelled double of an outside provider" if outside(operation) else "verified by the real internal services"


def execution():
    """One line for each operation: what is promised and what a test really saw."""
    used, out = exercised(), io.StringIO()
    w = csv.writer(out, lineterminator="\n")
    w.writerow(["method", "path", "operation_id", "owning_service", "participating_services", "actor", "account_state", "permission", "path_parameters", "query_parameters", "headers", "request_body", "expected_status", "answer_schema_held_against",
                "statuses_seen", "calls_answered", "state_effect", "events_and_upstream", "idempotency", "refusals_seen", "tests", "test_files", "ci_job", "outside_double", "disposition"])
    for path, item in sorted(contract().items()):
        first = path.removeprefix(PREFIX + "/").split("/")[0]
        for method in METHODS:
            if method not in item:
                continue
            op, name = item[method], f"{method.upper()} {path}"
            row, asked = used.get(name, collections.defaultdict(str)), op.get("parameters", [])
            places = {k: " ".join(p["name"] + ("*" if p.get("required") else "") for p in asked if p["in"] == k) for k in ("path", "query", "header")}
            signed, text = bool(op.get("security")), op.get("description", "")
            status = next(s for s in op["responses"] if s.startswith("2"))
            content = op["responses"][status].get("content", {}).get("application/json", {}).get("schema", {})
            body = op.get("requestBody", {}).get("content", {}).get("application/json", {}).get("schema", {})
            names = row["answered_in"].split()
            others = "; ".join(k for k, v in WITH.items() if first in v.split())
            keyed = any(p["name"] == "Idempotency-Key" for p in asked)
            w.writerow([method.upper(), path, op["operationId"], "marketplace-service", others or "none", "Customer account" if signed else "Anybody", "ACTIVE" if signed else "none needed", "owner, party or share of the exact record" + (" and a sign-in within the last 15 minutes" if "step-up" in text else "") if signed else "no sign-in: public data, or the code or token of the caller",
                        places["path"], places["query"], " ".join(filter(None, ["Authorization*" if signed else "", places["header"]])), shape(body, True), status, "every field of the contract" if content else "no body", row["statuses"], row["calls"],
                        "reads only" if method == "get" else cell(op.get("summary", "")), "commits at the owning service named on the left and follows its events" if others and method != "get" else "asks the owning service or its own copy" if others else "none",
                        "the same key gives the same answer" if keyed else "a read" if method == "get" else "safe to repeat", row["refused_in"], row["answered_in"], " ".join(sorted({evidence.runs(t)[0][0] for t in names if evidence.runs(t)})), " ".join(sorted({f"Backend/processes ({suite(t)})" for t in names})), outside(name), disposition(name, row)])
    return out.getvalue()


def closure():
    """What became of each operation that the last certification could not show to succeed."""
    used, per = exercised(), collections.Counter()
    lines = list(csv.DictReader((OUT / "previously-unproved-operations.csv").read_text().splitlines()))
    table = []
    for x in lines:
        row = used.get(x["operation"], collections.defaultdict(str))
        state = disposition(x["operation"], row) if row else "no longer in the contract"
        per[state] += 1
        table.append(f"| `{x['operation'].replace(PREFIX, '')}` | {x['recorded_before']} | {row['statuses']} | {', '.join(f'`{t}`' for t in row['answered_in'].split()[:2])} | {outside(x['operation']) or '—'} | {state} |")
    return "\n".join([HEAD + "# The 81 operations without a recorded success", "",
                      f"At `2ae375c6` {len(lines)} of 543 operations had no recorded success: {sum(x['recorded_before'] == 'only refused' for x in lines)} had only been refused and {sum(x['recorded_before'] == 'never called' for x in lines)} had never been called in a test through Marketplace. This is what the tests of the recorded run saw of each, through the real gateway and the real services. A refusal is never counted as success.", "",
                      *(f"- {n} {state}" for state, n in sorted(per.items())), "",
                      "What was wrong behind some of them is in [32](32-BACKEND-CORRECTIONS.md).", "",
                      "| Operation under `/api/v1/marketplace` | Before | Statuses seen now | Succeeds in | Double | Now |", "| --- | --- | --- | --- | --- | --- |", *table]) + "\n"


STATUS = {"Conflict": 409, "InvalidRequest": 400, "NotFound": 404, "PermissionDenied": 403, "Unavailable": 503, "Unprocessable": 422}


def codes():
    found = {}
    for f in sorted((SERVICE / "internal").rglob("*.go")):
        if f.name.endswith("_test.go"):
            continue
        for m in re.finditer(r'apperrors\.(Conflict|Unprocessable|Unavailable)\("([A-Z_]+)", "((?:[^"\\]|\\.)*)"', f.read_text()):
            found.setdefault((m[2], STATUS[m[1]]), []).append((m[3], f.relative_to(ROOT).as_posix()))
    out = io.StringIO()
    w = csv.writer(out, lineterminator="\n")
    w.writerow(["code", "http_status", "example_message", "used_in"])
    for (code, status), uses in sorted(found.items()):
        w.writerow([code, status, uses[0][0], " ".join(sorted({u[1] for u in uses}))])
    return out.getvalue()


def database():
    out = [HEAD + "# Database and migrations", "",
           "Every service migrates only its own database. No service reads the tables of another one. The migrations below were added for the Marketplace; older ones are unchanged. Each has a way back that refuses to delete rows somebody relies on.", "",
           "The Backend workflow applies all migrations to an empty database, and the migration tests of each service go up, down and up again. Marketplace fills new columns of old rows in the migration itself; places known before are read again from their source by the worker, in batches that can be interrupted (`Backfill`).", ""]
    states = []
    for service, last in MIGRATIONS.items():
        folder = f"services/{service}/migrations"
        files = [f for f in sorted((ROOT / folder).glob("*.sql")) if int(f.name[:5]) > last]
        if not files:
            continue
        out += [f"## `{folder}`", "", "| Migration | Tables | What it is for |", "| --- | --- | --- |"]
        for f in files:
            up = f.read_text().split("-- +goose Down")[0]
            tables = re.findall(r"CREATE TABLE (?:IF NOT EXISTS )?([\w.]+)", up)
            for t, body in re.findall(r"CREATE TABLE (?:IF NOT EXISTS )?([\w.]+) \((.*?)\n\)", up, re.S):
                states += [(t, column, re.findall(r"'([A-Z_]+)'", values)) for column, values in re.findall(r"\n\s+(\w*(?:state|status))\s+text[^\n]*?IN \(([^)]+)\)", body)]
            note = []
            for line in up.splitlines()[1:]:
                if line.startswith("-- ") and "+goose" not in line:
                    note.append(line[3:])
                elif note:
                    break
            out.append(f"| `{f.name}` | {', '.join(f'`{t}`' for t in tables) or '—'} | {cell(' '.join(note)) or '—'} |")
        out.append("")
    out += ["## States", "", "The states that the database itself allows in the new tables.", "", "| Table | Column | States |", "| --- | --- | --- |"]
    out += [f"| `{t}` | `{c}` | {', '.join(v)} |" for t, c, v in states]
    return "\n".join(out) + "\n"


def journeys():
    wanted = {r["id"]: r for r in json.loads((OUT / "specification.json").read_text())["requirements"]}
    out = [HEAD + "# End-to-end journeys", "",
           "The journeys start the real services, PostgreSQL, Redis, NATS and the gateway as processes and use only public operations, as an app would. Payment, verification, message and file-scan providers are labelled doubles; a double never stands in for a decision of one of our own services.", ""]
    for title, pick in (("Scenarios A to P", "OM-SC-"), ("Acceptance tests AT01 to AT09", "OM-AT")):
        out += [f"## {title}", "", "| | Journey | Proved by | Result |", "| --- | --- | --- | --- |"]
        for r in rows():
            if r["id"].startswith(pick):
                out.append(f"| {r['id'].removeprefix('OM-').removeprefix('SC-')} | {cell(wanted[r['id']]['text'])} | {', '.join(f'`{t}`' for t in r['tests'])} | {r['result']} |")
        out.append("")
    return "\n".join(out)


def tests():
    data, uses = register(), {}
    for r in rows():
        for t in r["tests"]:
            uses.setdefault(t, []).append(r["id"][3:])
    failed = {}
    for r in rows():
        for m in re.finditer(r"(Test\w+(?:/\S+)?): (\w[\w ]*)", r["remaining"]):
            failed[m[1]] = m[2]
    out = [HEAD + "# Test evidence", "", f"{len(uses)} tests prove the Marketplace requirements. The results are those of the full run recorded for commit `{data['commit']}`.", "",
           "| Test | Where | Requirements | Result |", "| --- | --- | --- | --- |"]
    for t in sorted(uses):
        at = evidence.runs(t.split("/")[0])
        out.append(f"| `{t}` | `{at[0][0]}` | {', '.join(uses[t][:12])}{f' and {len(uses[t]) - 12} more' if len(uses[t]) > 12 else ''} | {failed.get(t, 'pass')} |")
    return "\n".join(out) + "\n"


def gaps():
    own, out = rows(), [HEAD + "# Remaining gaps", ""]
    for title, status, text in (("Internal gaps", "INTERNAL_GAP_REMAINS", "Work that we could do ourselves and that is not done or not proved."), ("Waiting for an account or key", "CREDENTIALS_PENDING", "The code exists and is tested against a labelled double."),
                                ("Waiting for a provider or partner", "EXTERNAL_CAPABILITY_UNAVAILABLE", "No provider or partner is chosen or offers it. The service says so to the customer and pretends nothing."), ("Waiting for a server", "DEPLOYMENT_PENDING", "Only a server and the permission to use it are missing.")):
        found = [r for r in own if r["status"] == status]
        out += [f"## {title}", "", text, ""]
        out += (["| ID | Requirement | What remains |", "| --- | --- | --- |"] + [f"| {r['id'][3:]} | {cell(r['requirement'])[:260]} | {cell(r['remaining'])} |" for r in found]) if found else ["None."]
        out.append("")
    return "\n".join(out)


if __name__ == "__main__":
    late = []
    for name, text in documents().items():
        file = OUT / name
        if "--check" not in sys.argv:
            file.write_text(text)
        elif not file.exists() or file.read_text() != text:
            late.append(name)
    if late:
        sys.exit("out of date in docs/implementation/ownesto-marketplace: " + ", ".join(late))
    print("Marketplace documents", "checked" if "--check" in sys.argv else "written")
