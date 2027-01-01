#!/usr/bin/env python3
"""Writes the generated Professional Services documents.

    documents.py [--check]

The inputs are the exported contract, the catalogue, the requirement map and
the recorded test results. A requirement without a test, a test that does not
exist, or a term that neither the contract nor a named test contains is an
error; it is never written as covered.
"""
import collections
import json
import pathlib
import re
import sys

import testsource

ROOT = pathlib.Path(__file__).resolve().parents[2]
DOCS = ROOT / "docs/implementation/professional-services"
SERVICE = ROOT / "services/professional-services-service"
MAP = pathlib.Path(__file__).parent / "traceability"
HEAD = "<!-- Written by scripts/professional_services/documents.py. Do not edit. -->\n"

load = lambda p: json.loads(p.read_text())
registry = load(ROOT / "contracts/registry/professional-services.json")
sections = load(MAP / "sections.json")
requirements = load(MAP / "requirements.json")
catalogue = load(DOCS / "database-catalogue.json")
results = load(DOCS / "test-results.json") if (DOCS / "test-results.json").exists() else {"commit": None, "suites": {}}
ci = load(DOCS / "ci-results.json") if (DOCS / "ci-results.json").exists() else {"problems": ["not run"]}
WHERE = {"SEC": ["PS-02", "PS-04"], "DATA": ["PS-05", "PS-19"], "API": ["PS-32"], "FLOW": ["PS-04", "PS-14", "PS-16"], "MIG": ["PS-02"], "DOC": [], "CERT": [], "REL": ["PS-32"]}
WORK = {"INT-00": ["PS-32"], "INT-01": ["PS-04", "PS-14", "PS-25"], "INT-02": ["PS-04"], "INT-03": ["PS-24"], "INT-04": ["PS-03"], "INT-05": ["PS-16"], "INT-06": ["PS-02"], "INT-07": ["PS-05", "PS-22"], "INT-08": ["PS-18"],
        "INT-09": ["PS-17", "PS-19"], "INT-10": ["PS-18"], "INT-11": ["PS-26"], "INT-12": ["PS-32"]}


def prose(name):
    """A hand-written part. Every operation it names must exist."""
    text = (DOCS / "source" / name).read_text()
    known = {(o["method"], re.sub(r"\{\w+\}", "{}", o["path"])) for o in registry["operations"]}
    for method, path in re.findall(r"`(GET|POST|PUT|DELETE) (/[^`\s]*)`", text):
        plain = re.sub(r"\{\w+\}", "{}", path)
        if not any(m == method and (p == plain or p.endswith(plain) or plain.endswith(("/{}", "/{records}")) and p.startswith(plain[:-3])) for m, p in known):
            sys.exit(f"{name} names an operation that does not exist: {method} {path}")
    return text


def md(text):
    return str(text).replace("|", "\\|").replace("\n", " ")


def lines():
    for raw in (MAP / "map.txt").read_text().splitlines():
        if raw.strip() and not raw.startswith("#"):
            key, terms, tests, note = [x.strip() for x in raw.split("|")]
            yield key, terms.split(), tests.split(), note


def areas(key, tests):
    if m := re.match(r"V5-P?(\d\d)|PS-(\d\d)\.", key):
        return ["PS-" + (m[1] or m[2])]
    if key in sections:
        return [key]
    if key[3:] in WORK:
        return WORK[key[3:]]
    if m := re.match(r"PS-([A-Z]+)-\d\d$", key):
        return WHERE[m[1]]
    return sorted({"PS-" + m[1] for t in tests if (m := re.match(r"TestPS(\d\d)", t))})


def outcome(test):
    """pass only when every suite that ran the test passed it."""
    seen = [r[0] for s in results["suites"].values() for r in s["tests"].get(test, {}).values()]
    return "NOT_RUN" if not seen else "fail" if "fail" in seen else "skip" if "skip" in seen else "pass"


def traceability():
    contract = json.dumps(registry)
    code = "\n".join(p.read_text() for d in ("internal", "migrations") for p in sorted((SERVICE / d).rglob("*")) if p.suffix in (".go", ".sql") and not p.name.endswith("_test.go"))
    out, errors = [], []
    for key, terms, tests, note in lines():
        if key not in requirements:
            errors.append(f"{key} is not a requirement")
            continue
        if not tests:
            errors.append(f"{key} names no test")
        found = {t: testsource.places(t) for t in tests}
        errors += [f"{key}: {t} does not exist" for t, p in found.items() if not p]
        body = "\n".join(testsource.source(t) for t in tests)
        errors += [f"{key}: {w} is not in the contract or the code" for w in terms if w not in contract and w not in code]
        errors += [f"{key}: no named test uses {w}" for w in terms if w not in body]
        where = areas(key, tests)
        operations = [o for o in registry["operations"] if o["tag"] in {t for a in where for t in sections[a]["tags"]}]
        ran = {t: outcome(t) for t in tests}
        kind, _, text = note.partition(":")
        kind = kind if kind in ("BLOCKER", "EQUIVALENT", "EXTERNAL", "CI") else ""
        if kind == "BLOCKER":
            status = "INTERNAL_BLOCKER_REMAINS"
        elif kind == "CI" and ci["problems"] or set(ran.values()) != {"pass"}:
            status = "IN_PROGRESS"
        else:
            status = "EQUIVALENT_IMPLEMENTATION_VERIFIED" if kind == "EQUIVALENT" else "PASS_VERIFIED"
        out.append({"id": key, "requirement": requirements[key], "status": status, "external": "EXTERNAL_ACTIVATION_PENDING" if kind == "EXTERNAL" else None, "note": text.strip() if kind else note, "workflows": kind == "CI", "areas": where,
                    "contract_terms": terms, "operations": [f"{o['method']} {o['path']}" for o in operations], "permissions": sorted({o["permission"] for o in operations if o.get("permission")}),
                    "tables": sorted({t for a in where for t in sections[a]["tables"]}), "code": [f"services/professional-services-service/internal/{c}" for c in sorted({c for a in where for c in sections[a]["code"]})],
                    "source_services": sorted({s for a in where for s in sections[a]["sources"]}), "tests": [{"name": t, "result": ran[t], "at": [f"{f}:{n}" for f, n, _ in found[t]]} for t in tests]})
    missing = set(requirements) - {r["id"] for r in out}
    errors += [f"{m} is not mapped" for m in sorted(missing)]
    if errors:
        sys.exit("\n".join(errors))
    count = collections.Counter(r["status"] for r in out)
    data = {"tested_commit": results["commit"], "status": count, "requirements": out}
    text = [HEAD, "# Requirements traceability\n", "Every numbered requirement of the specification, the tests that prove it and\nits status. `REQUIREMENTS_TRACEABILITY.json` adds the operations, permissions,\ntables, code and source services of each line.\n",
            f"Results come from `test-results.json`, recorded at commit `{results['commit']}`.\n",
            "How to read a line: a *term* is a field or code of the contract that the named\ntests must use; the generator refuses a line whose tests do not. A test name\nis evidence for the listed behaviour only, not a statement that the service is\nready for production.\n", "| Status | Lines |", "|---|---:|"]
    text += [f"| {k} | {v} |" for k, v in sorted(count.items())]
    groups = [("Original feature list", r"V5-\d\d-"), ("Original purpose areas", r"V5-P"), ("Original journeys and integration rules", r"V5-[JI]"), ("Security, data, interface and flow", r"PS-(SEC|DATA|API|FLOW)"), ("Service requirements", r"PS-\d\d$"),
              ("Integrations", r"PS-INT"), ("Migration, documents, certification and release", r"PS-(MIG|DOC|CERT|REL)"), ("Acceptance journeys", r"PS-J")]
    for title, pattern in groups:
        text += [f"\n## {title}\n", "| ID | Requirement | Terms proven | Tests | Status |", "|---|---|---|---|---|"]
        for r in out:
            if re.match(pattern, r["id"]):
                note = f"<br>{md(r['note'])}" if r["note"] else ""
                extra = "<br>EXTERNAL_ACTIVATION_PENDING" if r["external"] else ""
                text.append(f"| {r['id']} | {md(r['requirement'])} | {', '.join(f'`{t}`' for t in r['contract_terms'])} | {'<br>'.join(t['name'] + ('' if t['result'] == 'pass' else ' (' + t['result'] + ')') for t in r['tests'])} | {r['status']}{extra}{note} |")
    return {"REQUIREMENTS_TRACEABILITY.json": json.dumps(data, indent=1, ensure_ascii=False) + "\n", "REQUIREMENTS_TRACEABILITY.md": "\n".join(text) + "\n"}


def certification():
    """The test report and the verdict, from recorded results only."""
    if not results["commit"]:
        return {}
    lines = json.loads(traceability()["REQUIREMENTS_TRACEABILITY.json"])["requirements"]
    count = collections.Counter(r["status"] for r in lines)
    bad = [(s, t, p, r[0]) for s, e in results["suites"].items() for t, where in e["tests"].items() for p, r in where.items() if r[0] != "pass"]
    broken = [(s, p) for s, e in results["suites"].items() for p, a in e["packages"].items() if a == "fail"]
    stock = results["inventory"]
    text = [HEAD, "# Test and certification report\n", f"Commit under test: `{results['commit']}`. Runs against real PostgreSQL, Redis and\nNATS. Process suites start the built services and call them through the gateway;\npayment, mail and AI providers are doubles.\n",
            "| Suite | Top-level tests | Passed, with subtests | Failed | Skipped | Packages |", "|---|---:|---:|---:|---:|---:|"]
    for s, e in sorted(results["suites"].items()):
        text.append(f"| {s} | {sum(len(w) for w in e['tests'].values())} | {e['totals'].get('pass', 0)} | {e['totals'].get('fail', 0)} | {e['totals'].get('skip', 0)} | {len(e['packages'])} |")
    text += ["", "Not passed: " + ("none." if not bad and not broken else ""), *[f"- {s}: {t} ({p}): {a}" for s, t, p, a in bad], *[f"- {s}: package {p} failed" for s, p in broken], "",
             "## Against the reference commit\n", f"`{stock['reference']}` had {stock['before']} test functions outside the archive; this commit has {stock['after']}.",
             "No test of the reference commit was removed or renamed." if not stock["removed"] else "Removed or renamed: " + ", ".join(stock["removed"]),
             *[f"`{a}` moved with its code to `{b}`." for a, b in stock.get("moved", {}).items()], "",
             "## Acceptance journeys\n", "| Journey | Status | Tests |", "|---|---|---|"]
    text += [f"| {r['id']} | {r['status']} | {', '.join(t['name'] for t in r['tests'])} |" for r in lines if r["id"].startswith("PS-J")]
    open_ = [r for r in lines if r["status"] in ("INTERNAL_BLOCKER_REMAINS", "IN_PROGRESS", "NOT_STARTED")]
    done = not open_ and not bad and not broken
    verdict = "INTERNAL_ENGINEERING_COMPLETE — EXTERNAL_ACTIVATION_AND_DEPLOYMENT_PENDING" if done else "INTERNAL_BLOCKER_REMAINS"
    final = [HEAD, "# Final acceptance\n", f"**{verdict}**\n", f"Evidence was recorded at commit `{results['commit']}`.\n", "| Status | Requirements |", "|---|---:|", *[f"| {k} | {v} |" for k, v in sorted(count.items())], "", "## Open\n",
             *([f"- **{r['id']}** ({r['status']}): {r['note'] or r['requirement']}" for r in open_] or ["Nothing inside this repository."]), "", prose("acceptance.md")]
    if "commit" in ci:
        w = ["## Staging workflows\n", f"Commit `{ci['commit']}` of `staging`. The workflow *Professional Services acceptance* repeats this\njudgement for every later staging commit and keeps it as the artifact\n`professional-services-acceptance` of that commit.\n", "| Workflow | Run | Attempt | Jobs | Result |", "|---|---|---:|---:|---|",
             *[f"| {n} | [{r['run']}]({r['url']}) | {r['attempt']} | {r['jobs']} | {r['conclusion']} |" for n, r in ci["workflows"].items()], "", "Repeated after a failure on this commit: " + ("; ".join(x for r in ci["workflows"].values() for x in r["repeated"]) or "none") + ".", "", "| Suite | Top-level tests | Passed, with subtests | Failed | Skipped |", "|---|---:|---:|---:|---:|",
             *[f"| {n} | {s['tests']} | {s['with_subtests'].get('pass', 0)} | {s['with_subtests'].get('fail', 0)} | {s['with_subtests'].get('skip', 0)} |" for n, s in ci["suites"].items()], "", "Published images, by digest:\n", *[f"- `{i}`" for _, i in sorted(ci["images"].items())],
             "", "Problems: " + ("none." if not ci["problems"] else "; ".join(ci["problems"])), ""]
        text += ["", *w]
        final += ["", *w]
    return {"TEST_AND_CERTIFICATION_REPORT.md": "\n".join(text) + "\n", "FINAL_ACCEPTANCE.md": "\n".join(final).rstrip() + "\n"}


def authorization():
    text = [HEAD, prose("authorization.md"), "## Roles\n", "A cell is filled when the role holds the permission. A personal workspace has\nthe permissions of its owner without the `firm.*` ones.\n"]
    roles = sorted(registry["roles"])
    text += ["| Permission | " + " | ".join(r.replace("_", " ").title() for r in roles) + " | Meaning |", "|---|" + "---|" * (len(roles) + 1)]
    for p, meaning in sorted(registry["permissions"].items()):
        text.append(f"| `{p}` | " + " | ".join("yes" if p in registry["roles"][r] else "" for r in roles) + f" | {md(meaning)} |")
    text += ["\n## Operations by permission\n", "Audiences: `actor` is a signed-in professional; `client` is a customer whose own\nservice vouches for them, or a holder of a client link; `internal` is a named\nservice; `public` needs no account.\n", "| Audience | Permission | Operations | Second factor or fresh sign-in |", "|---|---|---:|---:|"]
    count = collections.defaultdict(lambda: [0, 0])
    for o in registry["operations"]:
        c = count[o["audience"], o.get("permission") or ""]
        c[0] += 1
        c[1] += bool(o.get("step_up") or o.get("mfa"))
    text += [f"| {a} | {f'`{p}`' if p else 'own record or party check'} | {n} | {s} |" for (a, p), (n, s) in sorted(count.items())]
    return {"AUTHORIZATION_MODEL.md": "\n".join(text) + "\n"}


def machines():
    text = [HEAD, "# State machines\n", "The code refuses a move that is not listed, and a database trigger refuses it\nagain. `TestPSStateMachinesMatchTriggers` compares both lists.\n"]
    for name, moves in sorted(registry["state_machines"].items()):
        steps = collections.defaultdict(list)
        for m in moves.split(","):
            a, b = m.split(">")
            steps[a].append(b)
        text += [f"## {name}\n", "| From | To |", "|---|---|"] + [f"| {a} | {', '.join(b)} |" for a, b in steps.items()]
        final = sorted({b for v in steps.values() for b in v} - set(steps))
        text.append(f"\nEnds in: {', '.join(final) or 'no final state'}.\n")
    return {"STATE_MACHINES.md": "\n".join(text)}


def model():
    owner = collections.defaultdict(list)
    for s, v in sections.items():
        for t in v["tables"]:
            owner[t].append(s)
    text = [HEAD, "# Data model\n", "PostgreSQL tables of `professional_services_db`. No other service reads them, and no\nforeign key leaves the database. Money is whole minor units with a currency;\nquantities are `numeric`; times are `timestamptz`. References to other services\nare ids together with the name of the service that owns them.\n",
            "`database-catalogue.json` has every default, check and index.\n", "| Table | Areas | Columns | References | Guards |", "|---|---|---:|---|---|"]
    for t, b in catalogue["current"].items():
        refs = sorted({m[1] for r in b["rules"] if (m := re.search(r"REFERENCES (\w+)", r))})
        text.append(f"| `{t}` | {', '.join(owner[t]) or 'legacy'} | {len(b['columns'])} | {', '.join(refs)} | {', '.join(b['triggers'])} |")
    text.append("\n## Columns\n")
    for t, b in catalogue["current"].items():
        text += [f"### {t}\n", ", ".join(f"`{c['name']}` {c['type']}{'' if c['required'] else ' (optional)'}" for c in b["columns"]) + "\n"]
    return {"DATA_MODEL.md": "\n".join(text)}


def migration():
    old, new = catalogue["original"], catalogue["current"]
    text = [HEAD, prose("migration.md"), "## Every original table and column\n", "Migration 00024 removes the password hash. The version 9 comparison schema comes from a downgrade and contains its empty rollback default. All other columns retain their types, defaults and nullability.\n"]
    for t, b in old.items():
        now = {c["name"]: c for c in new[t]["columns"]}
        retained = b["columns"]
        if t == "domain_accounts":
            retired = [c for c in retained if c["name"] == "password_hash"]
            if len(retired) != 1 or retired[0]["type"] != "text" or "password_hash" in now:
                sys.exit("00024 must remove the legacy password hash")
            retained = [c for c in retained if c["name"] != "password_hash"]
        changed = [c["name"] for c in retained if now.get(c["name"]) != c]
        if changed:
            sys.exit(f"{t}: original columns changed: {changed}")
        added = [c["name"] for c in new[t]["columns"] if c["name"] not in {x["name"] for x in b["columns"]}]
        lost, gained = [r for r in b["rules"] if r not in new[t]["rules"]], [r for r in new[t]["rules"] if r not in b["rules"]]
        text += [f"### {t}\n", "| Column | Type | NULL | Default |", "|---|---|---|---|"] + [f"| `{c['name']}` | {c['type']} | {'no' if c['required'] else 'yes'} | {md(c['default'] or '')} |" for c in b["columns"]]
        text.append("\nAdded columns: " + (", ".join(f"`{a}`" for a in added) or "none") + ".")
        text.append("Uniqueness and references: " + ("; ".join(f"`{r}`" for r in b["rules"] if not r.startswith("CHECK")) or "none") + ".")
        for i in b["unique"]:
            text.append(f"Unique index: `{i}`.")
        if lost or gained:
            text.append("Changed rules: " + "; ".join([f"removed `{r}`" for r in lost] + [f"added `{r}`" for r in gained]) + ".")
        key = next((re.search(r"\((.*)\)", r)[1] for r in b["rules"] if r.startswith("PRIMARY")), "")
        text.append(f"Reconciliation: `SELECT count(*),md5(string_agg(x::text,'' ORDER BY {key})) FROM (SELECT {','.join(c['name'] for c in retained)} FROM {t}) x` gives the same answer before and after.\n")
    return {"MIGRATION_RECONCILIATION.md": "\n".join(text)}


def shape(schema, depth=0):
    kind = schema.get("type")
    kind = "/".join(kind) if isinstance(kind, list) else kind
    if schema.get("enum"):
        return " or ".join(f"`{x}`" for x in schema["enum"])
    if kind == "array":
        return "list of " + shape(schema.get("items", {}), depth + 1)
    if schema.get("properties") and depth < 3:
        need = set(schema.get("required", []))
        return "{" + ", ".join(f"{k}{'*' if k in need else ''}: {shape(v, depth + 1)}" for k, v in schema["properties"].items()) + "}"
    return schema.get("format") or kind or "object"


def specialists():
    text = [HEAD, prose("specialists.md")]
    for s in ("PS-06", "PS-07", "PS-08", "PS-09", "PS-10", "PS-11", "PS-12", "PS-13", "PS-22", "PS-23", "PS-24"):
        tag = sections[s]["tags"][0]
        text += [f"## {tag}\n", f"{requirements[s]}. A field with `*` is required.\n"]
        for o in registry["operations"]:
            if o["tag"] != tag or o["method"] != "POST":
                continue
            data = o.get("request", {}).get("properties", {}).get("data") or o.get("request", {})
            text += [f"**`POST {o['path']}`** — {o['summary']} (`{o.get('permission', '')}`)\n"]
            need = set(data.get("required", []))
            text += [f"- `{k}{'*' if k in need else ''}`: {shape(v, 1)}" for k, v in data.get("properties", {}).items()] + [""]
    return {"SPECIALIST_WORKFLOW_AND_REPORTS.md": "\n".join(text)}


def handoff():
    text = [HEAD, prose("handoff.md"), "## Operations by screen area\n", "The OpenAPI document `contracts/public/openapi/professional-services.yaml` and the\nPostman collection hold every request, answer and example. `key` means that the\n`Idempotency-Key` header is required; `fresh` means a recent sign-in; `second factor`\nmeans that a second factor is needed.\n"]
    proven = collections.defaultdict(list)
    for key, _, tests, _ in lines():
        if re.match(r"PS-\d\d$", key):
            for tag in sections[key]["tags"]:
                proven[tag] += [t for t in tests if t not in proven[tag]]
    by = collections.defaultdict(list)
    for o in registry["operations"]:
        by[o["tag"]].append(o)
    for tag, operations in sorted(by.items()):
        text += [f"### {tag}\n", f"Tests: {', '.join(proven[tag]) or 'covered with the area that offers the operation'}.\n", "| Operation | Who | Permission | Needs | Purpose |", "|---|---|---|---|---|"]
        for o in operations:
            needs = [w for f, w in (("idempotency_key", "key"), ("step_up", "fresh"), ("mfa", "second factor")) if o.get(f)]
            text.append(f"| `{o['method']} {o['path']}` | {o['audience']} | {o.get('permission') or ''} | {', '.join(needs)} | {md(o['summary'])} |")
        text.append("")
    return {"FRONTEND_HANDOFF.md": "\n".join(text)}


def main():
    check, stale = "--check" in sys.argv, []
    for part in (traceability, certification, authorization, machines, model, migration, specialists, handoff):
        for name, text in part().items():
            path = DOCS / name
            if check and (not path.exists() or path.read_text() != text):
                stale.append(name)
            elif not check:
                path.write_text(text)
    if stale:
        sys.exit("run scripts/professional_services/documents.py; out of date: " + ", ".join(stale))
    print("documents are current" if check else "documents written")


if __name__ == "__main__":
    main()
