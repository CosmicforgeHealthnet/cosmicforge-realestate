"""One register of every historical and current requirement.

It joins the reviewed matrices of the four specifications with the reviewed
maps of the system-wide closure, and takes the outcome of every named test from
the recorded run of one commit. The status is computed, never written by hand:
a requirement whose test did not run, or did not pass, is an internal gap.

    python scripts/closure/register.py            write the register
    python scripts/closure/register.py --check    fail when it is out of date
"""
import collections
import functools
import json
import pathlib
import re
import sys

import evidence
import testsource
from evidence import ROOT

IMPL = ROOT / "docs/implementation"
OUT = IMPL / "system-closure"
RECORD = IMPL / "professional-services/test-results.json"
TEST = re.compile(r"Test\w+(?:/\w+)*")
DONE, EQUAL, GAP = "IMPLEMENTED_AND_VERIFIED", "EQUIVALENT_IMPLEMENTATION_VERIFIED", "INTERNAL_GAP_REMAINS"
# The engineering of these is complete; the reason why it is not in use differs.
CAPABILITY, CREDENTIALS, DEPLOYMENT, DEFERRED = "EXTERNAL_CAPABILITY_UNAVAILABLE", "CREDENTIALS_PENDING", "DEPLOYMENT_PENDING", "DEFERRED_SCOPE"
WAITING = {CAPABILITY: "Waiting for a capability that does not exist yet", CREDENTIALS: "Waiting for an account or key",
           DEPLOYMENT: "Waiting for a deployment", DEFERRED: "Deferred by instruction"}
SERVICE = re.compile(r"(?:services|gateway)/([a-z-]+)(?:/origins/(owner|business))?|tests/(e2e)|(shared/go)")


@functools.cache
def record():
    data, found = json.loads(RECORD.read_text()), collections.defaultdict(list)
    for suite, s in data["suites"].items():
        for name, packages in s["tests"].items():
            found[name] += [outcome[0] for outcome in packages.values()]
    return data["commit"], found


@functools.cache
def source(name):
    return testsource.source(name)


@functools.cache
def outcome(name):
    """pass, fail or not run; a subtest passes with its parent, but must exist."""
    parent, _, sub = name.partition("/")
    if not evidence.runs(parent):
        return "unknown test"
    results = record()[1].get(parent, [])
    if not results:
        return "not run"
    return "pass" if set(results) == {"pass"} else "fail"


@functools.cache
def waiting():
    """external.map: why each requirement that depends on somebody else waits."""
    out = {}
    for line in (pathlib.Path(__file__).parent / "external.map").read_text().splitlines():
        if line and not line.startswith("#"):
            status, _, ids = line.partition(":")
            for key in ids.split():
                if status not in WAITING or key in out:
                    sys.exit(f"external.map: {status} {key}")
                out[key] = status
    return out


def services(code, extra=()):
    out = []
    for c in code:
        m = SERVICE.search(c)
        name = m and (m[1] and m[1] + (f" ({m[2]})" if m[2] else "") or m[3] or m[4])
        if name and name not in out:
            out.append(name)
    return out + [x for x in extra if x not in out]


def row(key, document, text, code, api, who, tests, kind="", note="", participating=()):
    tests = list(dict.fromkeys(tests))
    results = {t: outcome(t) for t in tests}
    bad = {t: r for t, r in results.items() if r != "pass"}
    found = services(code, participating)
    if kind == "GAP" or bad:
        status = GAP
        note = "; ".join(filter(None, [note, *(f"{t}: {r}" for t, r in bad.items())]))
    elif kind in ("EXTERNAL", "FUTURE"):
        status = waiting().get(key) or sys.exit(f"{key}: external.map does not say what it waits for")
    elif not tests and kind != "CI":
        status, note = GAP, "no test named"
    else:
        status = EQUAL if kind == "EQUIVALENT" else DONE
    result = f"{len(tests)} of {len(tests)} passed" if tests and not bad else f"{len(tests) - len(bad)} of {len(tests)} passed" if tests else "checked by a workflow"
    return {"id": key, "source": document, "requirement": " ".join(text.split()), "responsible": found[0] if found else "platform", "participating": found[1:],
            "implementation": code, "api_or_event": api, "authorization": who, "tests": tests, "result": result, "status": status, "remaining": note}


def from_map(line, document, text=None):
    tests = [t["name"] for group in line["tests"].values() for t in group]
    return row(line["id"].removeprefix("PM."), document, text or line["title"], line["code"], sorted(line["routes"]), line["authorization"], tests, line["kind"], line["note"])


MOVED = re.compile(r"^services/(business|individual-owner)(?:-operations)?-service/")


def current(path):
    """The two older services now live in property-operations-service."""
    moved = MOVED.sub(lambda m: f"services/property-operations-service/origins/{'business' if m[1] == 'business' else 'owner'}/", path)
    retained = path.replace("services/", "archive/", 1)  # tests that the service still runs from the archive
    return moved if moved == path or (ROOT / moved).exists() else retained


def paths(text):
    """The repository paths that a free text names."""
    return [p for p in dict.fromkeys(re.findall(r"[\w.-]+(?:/[\w.-]+)+", text)) if (ROOT / p).exists()]


PROVIDER_ACCESS = "The active session of the person, then the owner or staff permission of the exact workspace"


# The published contract and the general rule of a service, for a row whose matrix names no single operation or permission.
GENERAL = {"Professional": ("contracts/public/openapi/professional-services.yaml", "The active session of the person, then their membership and permission in the exact case, firm or institution"),
           "Property Manager": ("contracts/public/openapi/property-manager.yaml", "The active session of the manager or staff member, then a current mandate for the exact property and action"),
           "Property Operations": ("contracts/public/openapi/property-operations.v1.yaml", "The active session of the person, then ownership or a current grant in the exact workspace"),
           "Vendor": ("contracts/public/openapi/artisan.yaml", PROVIDER_ACCESS)}


def provider_routes():
    """The registered operations of the provider service, by the file of their handler."""
    found, prefix = collections.defaultdict(list), "/api/v1/vendor-artisan"
    for line in (IMPL / "vendor-artisan/api-event-worker-inventory.md").read_text().splitlines():
        if line.startswith("## "):
            prefix = "/api/v1/vendor-artisan" if line == "## Gateway operations" else "/internal/v1"
        if m := re.match(r"\| ([A-Z]+) (/\S*) \| ([^|]+) \| \[\w+\]\(\.\./\.\./\.\./([^)]+)\)", line):
            found[m[4]].append((f"{m[1]} {prefix}{m[2]}", m[3]))
    return found


def provider_access(r, provider):
    """What a row's own files serve, and to whom. A rule of another service keeps the text of the specification."""
    hits = [x for p in r["code_path"].split("; ") for x in provider.get(p, [])]
    routes = sorted({route for route, _ in hits}) or [x for x in (r.get("api"), r.get("events_workers")) if x and x not in ("—", "None")]
    who = sorted({access for _, access in hits} - {"Account"})
    return routes or ["contracts/public/openapi/artisan.yaml"], PROVIDER_ACCESS + ("; also " + ", ".join(who) if who else "")


def load(name):
    return json.loads((IMPL / name).read_text())


def build():
    errors, lines = [], {}
    for name in ("system.map", "marketplace.map", "property_operations.map", "supplement.map"):
        found, wrong = evidence.reviewed(name)
        errors += wrong
        lines[name] = {x["id"]: x for x in found}
    extra, used, rows = lines["supplement.map"], set(), []

    def replaced(key, document, text):
        used.add(key)
        rows.append(from_map(extra[key], document, text))

    rows += [from_map(x, "System-wide closure instruction with its authentication and administration corrections") for x in lines["system.map"].values()]

    document = "Ownesto Marketplace Specification v1.0"
    wanted = {r["id"]: r for r in load("ownesto-marketplace/specification.json")["requirements"]}
    errors += [f"{key}: not reviewed in marketplace.map" for key in wanted if key not in lines["marketplace.map"]]
    errors += [f"{key}: not in the specification" for key in lines["marketplace.map"] if key not in wanted]
    rows += [from_map(line, document, ": ".join(x for x in (wanted[key]["title"], wanted[key]["text"]) if x)) for key, line in lines["marketplace.map"].items() if key in wanted]

    document = "Professional Property Services Specification v1.0"
    for r in load("professional-services/REQUIREMENTS_TRACEABILITY.json")["requirements"]:
        kind = "EXTERNAL" if r["external"] else "EQUIVALENT" if r["status"].startswith("EQUIVALENT") else ""
        rows.append(row(r["id"], document, r["requirement"], r["code"], r["operations"], "; ".join(r["permissions"]), [t["name"] for t in r["tests"]], kind, r["note"], r["source_services"]))

    document = "Property Manager Specification v1.0"
    for r in load("property-manager-requirements-matrix.json")["rows"]:
        if (key := "PM." + r["id"]) in extra:
            replaced(key, document, r["behavior"])
            continue
        kind = "EXTERNAL" if r["status"] == "EXTERNAL_PENDING" else "" if r["status"] == "DONE" else "GAP"
        code = paths(r["code"]) or [f"services/{s}" for s in re.findall(r"[a-z-]+-service", r["owning_service"]) if (ROOT / "services" / s).exists()] or ["services/property-manager-service"]
        rows.append(row("PM-" + r["id"], document, r["behavior"], code, [x for x in (r["api"], r["event"]) if x], r["security"], TEST.findall(r["named_test"]), kind, r["dependency"]))

    document = "Vendor and Artisan Specification v1.1"
    provider, spec = provider_routes(), ["contracts/public/openapi/artisan.yaml"]
    matrix = load("vendor-artisan-requirements-matrix.json")
    for r in matrix["requirements"]:
        if r["id"] in extra:
            replaced(r["id"], document, r["requirement"])
            continue
        rows.append(row(r["id"], document, f"{r['title']}: {r['requirement']}", [current(p) for p in r["code_path"].split("; ")], *provider_access(r, provider), TEST.findall(r["test_name"]), "" if r["status"] == "DONE" else "GAP"))
    for r in matrix["journeys"]:
        rows.append(row("VA-" + r["id"], document, f"{r['title']}: {r['acceptance']}", ["services/vendor-artisan-service", "tests/e2e"], spec, PROVIDER_ACCESS, TEST.findall(r["test_name"]), "" if r["status"] == "DONE" else "GAP"))

    matrix = load("property-operations-consolidation/requirement-regression-matrix.json")
    document = "Property Operations consolidation plan"
    for r in matrix["workstreams"] + matrix["journeys"]:
        if r["id"] in extra:
            replaced(r["id"], document, r["description"])
            continue
        tests = [t for t in r["positive_tests"] + r["negative_tests"] if TEST.fullmatch(t)]
        rows.append(row(r["id"], document, r["description"], ["services/property-operations-service", "tests/e2e"], r["target_operations"], r["authorization"] or "", tests, "" if r["status"] == "DONE" else "GAP"))
    for part, document in (("business", "Business Property Operations Specification v1.0"), ("owner", "Individual Owner Specification v1.0")):
        for r in matrix[part]:
            if r["id"] not in lines["property_operations.map"]:
                errors.append(f"{r['id']}: not reviewed in property_operations.map")
                continue
            rows.append(from_map(lines["property_operations.map"][r["id"]], document, r["description"]))

    for r in rows:
        contract, rule = next((v for k, v in GENERAL.items() if r["source"].startswith(k)), (None, "Not a user action: a property of the system"))
        r["authorization"] = rule if r["authorization"] in ("", "-") else r["authorization"]
        r["api_or_event"] = r["api_or_event"] or [x for x in [contract] if x]
    errors += [f"{key}: replaces no requirement" for key in sorted(set(extra) - used)]
    errors += [f"{key}: twice in the register" for key, n in collections.Counter(r["id"] for r in rows).items() if n > 1]
    errors += [f"{key}: external.map names no waiting requirement" for key in waiting() if key not in {r["id"] for r in rows if r["status"] in (*WAITING, GAP)}]
    for r in rows:
        errors += [f"{r['id']}: {c} does not exist" for c in r["implementation"] if not (ROOT / c).exists()]
        for t in r["tests"]:
            sub = t.partition("/")[2]
            if sub and any(s.replace("_", " ") not in re.sub(r"[_\s]+", " ", source(t.split("/")[0])) for s in sub.split("/")):
                errors.append(f"{r['id']}: {t} is not a subtest")
    return rows, errors


def cell(value):
    return " ".join(str(value).split()).replace("|", "\\|")


def short(items, n):
    return "<br>".join(f"`{x}`" for x in items[:n]) + (f"<br>and {len(items) - n} more" if len(items) > n else "") if items else "—"


def render(rows):
    commit = record()[0]
    order = [DONE, EQUAL, CREDENTIALS, CAPABILITY, DEPLOYMENT, DEFERRED, GAP]
    documents = list(dict.fromkeys(r["source"] for r in rows))
    count = collections.Counter((r["source"], r["status"]) for r in rows)
    out = ["# Requirements register", "",
           f"Generated by `scripts/closure/register.py`. {len(rows)} requirements. The results are those of the full run recorded for commit `{commit}`. The complete rows, with every file, route and test, are in `requirements-register.json`.", "",
           "A status is computed. A requirement with a named test that did not run or did not pass is an internal gap. The engineering of every row that waits is complete and tested; what differs is what it waits for.", "",
           "| Source | " + " | ".join(order) + " | Total |", "| --- |" + " --- |" * (len(order) + 1)]
    for d in documents:
        out.append(f"| {d} | " + " | ".join(str(count[d, s]) for s in order) + f" | {sum(count[d, s] for s in order)} |")
    out.append("| **All** | " + " | ".join(f"**{sum(count[d, s] for d in documents)}**" for s in order) + f" | **{len(rows)}** |")
    for title, wanted in (("Internal gaps", GAP), *((WAITING[s], s) for s in (CREDENTIALS, CAPABILITY, DEPLOYMENT, DEFERRED)), ("Met in another way than the text describes", EQUAL)):
        found = [r for r in rows if r["status"] == wanted]
        out += ["", f"## {title}", ""]
        out += ["| ID | Requirement | What remains |" if wanted != EQUAL else "| ID | Requirement | How it is met |", "| --- | --- | --- |"] + [f"| {r['id']} | {cell(r['requirement'])[:260]} | {cell(r['remaining']) or '—'} |" for r in found] if found else ["None."]
    for d in documents:
        out += ["", f"## {d}", "", "| ID | Requirement | Responsible (with) | Implementation | API or event | Tests | Result | Status |", "| --- | --- | --- | --- | --- | --- | --- | --- |"]
        for r in rows:
            if r["source"] == d:
                text = cell(r["requirement"])
                out.append(f"| {r['id']} | {text[:220] + ('…' if len(text) > 220 else '')} | {r['responsible']}{' (' + ', '.join(r['participating'][:4]) + ')' if r['participating'] else ''} | {short(r['implementation'], 2)} | {short(r['api_or_event'], 2)} | {short(r['tests'], 3)} | {r['result']} | {r['status']} |")
    return "\n".join(out) + "\n"


if __name__ == "__main__":
    rows, errors = build()
    if errors:
        sys.exit("\n".join(errors))
    data = json.dumps({"commit": record()[0], "summary": dict(collections.Counter(r["status"] for r in rows)), "requirements": "@"}, indent=1)
    files = {"requirements-register.json": data.replace('"@"', json.dumps(rows, ensure_ascii=False, indent=2)) + "\n",
             "REQUIREMENTS_REGISTER.md": render(rows)}
    for name, text in files.items():
        if "--check" not in sys.argv:
            (OUT / name).write_text(text)
        elif not (OUT / name).exists() or (OUT / name).read_text() != text:
            sys.exit(f"docs/implementation/system-closure/{name} is out of date")
    print(len(rows), "requirements", dict(collections.Counter(r["status"] for r in rows)))
