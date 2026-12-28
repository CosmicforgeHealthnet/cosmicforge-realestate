"""Trace v1.1 requirements to their source clauses, implementation and tests."""
import argparse
from collections import defaultdict, Counter
import json
from pathlib import Path
import re

from legacy_source_paths import ORIGINS, checkout_path

ROOT = Path(__file__).resolve().parents[2]
DOC = ROOT / "docs/implementation"
MATRIX = DOC / "vendor-artisan-requirements-matrix.json"
SPEC = ROOT / "docs/specifications/vendor-artisan-master-backend-v1.1.md"
OUT = DOC / "vendor-artisan-requirements-matrix.md"


def test_index():
    found = defaultdict(list)
    for tree in ("services", "gateway", "tests/e2e", "shared/go", *(f"archive/{key}" for key in ORIGINS)):
        for path in sorted((ROOT / tree).rglob("*_test.go")):
            for name in re.findall(r"^func (Test\w+)\(", path.read_text(encoding="utf-8"), re.M):
                found[name].append(path.relative_to(ROOT).as_posix())
    return found


def verified_tests(row, index):
    # Go test names are package-local. Require the exact checked-in source
    # to declare the test, including when another package uses the same name.
    names = list(dict.fromkeys(re.findall(r"\bTest\w+", row["test_name"])))
    refs = row.get("test_sources", {})
    if set(refs) != set(names) or any(checkout_path(refs[name]) not in index[name] for name in names):
        raise ValueError(f"Stale test source for {row['id']}")
    return {name: refs[name] for name in names}


def references(source):
    anchors = {}
    original = defaultdict(list)
    for number, line in enumerate(source.splitlines(), 1):
        ref = re.match(r"^(?:- |\*\*)(VA\d\d-(?:\d\d|[DAET]))(?: |:)", line)
        if ref:
            key = ref[1]
            if key in anchors:
                raise ValueError(f"Duplicate source {key}")
            anchors[key] = (number, line)
        old = re.match(r"^- (A\d\d) .*?: sections ([\d,\u2013 -]+)", line)
        if old:
            for group in old[2].split(","):
                limits = [int(x) for x in re.findall(r"\d+", group)]
                for section in range(limits[0], limits[-1]+1):
                    original[section].append(f"[{old[1]}](../specifications/{SPEC.name}#L{number})")
    if len(anchors) != 428 or len(set(v for items in original.values() for v in items)) != 21:
        raise ValueError("Check spec groups and Annex E crosswalk")
    return anchors, original


def clauses(row):
    # Avoid splitting decimals, route names and version numbers. A compound
    # list retains its qualifiers. A separate test mapping can be added to
    # the source matrix for a finer breakdown without reassigning group IDs.
    text = row["requirement"]
    children = row.get("clauses") or re.split(r"(?<=[.;])\s+(?!J\d\d\b)", text)
    if " ".join(children) != text or not all(children):
        raise ValueError(f"Source text changed for {row['id']}")
    return children


def cell(value):
    return value.replace("|", r"\|").replace("\n", " ")


def link(path, label):
    return f"[{label}](../../{checkout_path(path)})"


def trace_index(model, anchors, original):
    from render_provider_operations import SRC, routes, read

    inventory = json.loads(read(DOC / "vendor-artisan-inventory.json"))
    sources = {p.name: read(p) for p in sorted(SRC.glob("*.go")) if not p.name.endswith("_test.go")}
    handlers = {name: filename for filename, body in sources.items()
                for name in re.findall(r"func \(\w+ \*svc\) (\w+)\(", body)}
    files = model["section_sources"]
    if {str(i) for i in range(1, 57)} != set(files):
        raise ValueError("Missing or unexpected implementation sections")
    registered = [(op, access, handler, internal) for internal in (False, True)
                  for op, (access, handler) in routes(sources, internal).items()]
    tables = {name: m["file"] for m in inventory["migrations"]["vendor-artisan-service"]
              for name in m["tables_introduced"]}
    sections, requirements = {}, {}
    for number, paths in files.items():
        if not paths or len(paths) != len(set(paths)):
            raise ValueError(f"Check section sources {number}")
        filenames = set()
        for filename in paths:
            path = ROOT / checkout_path(filename)
            if not path.is_file() or path.suffix != ".go" or path.stem.endswith("_test"):
                raise ValueError(f"Check implementation file {filename}")
            if path.parent == SRC:
                filenames.add(path.name)
        texts = "\n".join(sources[f] for f in sorted(filenames))
        tokens = set(re.findall(r"\b[a-z_][a-z0-9_]+\b", texts))
        shared = "shared/go/domainkit/runtime.go" in paths
        if shared:
            texts += read(ROOT / "shared/go/domainkit/accounts.go") + read(ROOT / "shared/go/domainkit/sign_in.go")
        texts = texts.replace('Cfg.Area+".account.registered.v1"', 'artisan.account.registered.v1')
        operations = {}
        for op, access, handler, internal in registered:
            if handlers.get(handler) not in filenames and not (shared and handler == "Shared domain runtime"):
                continue
            verb, relative = op.split(" ", 1)
            prefix = "/internal/v1" if internal else "/api/v1/vendor-artisan"
            operations[f"{verb} {prefix}{relative}"] = {"access": access, "handler": handler}
        sections[number] = {
            "annex_e": [re.search(r"A\d\d", link)[0] for link in original[int(number)]],
            "files": paths,
            "provider_operations": dict(sorted(operations.items())),
            "provider_tables_and_first_migrations": {t: tables[t] for t in sorted(tokens.intersection(tables))},
            "provider_event_references": [e for e in inventory["event_schemas"] if e in texts],
            "provider_sweeps": [m for m in inventory["sweep_calls"] if handlers.get(m) in filenames],
        }
    for field, categories in (
        ("provider_operations", ["public_operations", "internal_operations"]),
        ("provider_event_references", ["event_schemas"]),
        ("provider_sweeps", ["sweep_calls"]),
    ):
        expected = {value for category in categories for value in inventory[category]}
        seen = {value for record in sections.values() for value in record[field]}
        if expected != seen:
            raise ValueError(f"Unmapped {field} in section_sources: {sorted(expected ^ seen)}")
    for row in model["requirements"]:
        key = row["id"]
        children = {}
        for index, part in enumerate(clauses(row), 1):
            ident = f"{key}.{index:02}"
            review = row.get("clause_reviews", {}).get(ident)
            child = {"text": part, "status": row["status"], "evidence_ref": key}
            if review:
                if review["text"] != part or not review["evidence"].strip():
                    raise ValueError(f"Invalid clause review for {ident}")
                if not set(review["tests"]) <= set(row.get("test_sources", {})):
                    raise ValueError(f"Check test mapping for {ident}")
                child = review
            children[ident] = child
        if set(row.get("clause_reviews", {})) - set(children):
            raise ValueError(f"Orphan review for {key}")
        if row["status"] == "DONE" and any(v["status"] != "DONE" for v in children.values()):
            raise ValueError(f"Open clause under {key}")
        requirements[key] = {"section_ref": str(row["section"]), "source_line": anchors[key][0],
                             "evidence": row["evidence"], "test_sources": row.get("test_sources", {}),
                             "clauses": children}
    return {
        "specification": SPEC.relative_to(ROOT).as_posix(),
        "basis": "Direct references in the mapped Provider files. Indirect calls and other services need source review. "
                 "Access identifies entry guards only. Child rows inherit the parent assessment unless reviewed separately.",
        "sections": sections, "requirements": requirements,
    }


def legacy_report(model, tests):
    """Check the private source crosswalk without requiring the document in CI."""
    original = model["legacy_v5"]
    if original["sha256"] != "c77223aa0d0a40d66142d17a012ef8cf1861ff977ade28458f1b4dc340a67ebc":
        raise ValueError("Unexpected V5 source")
    groups = {r["id"]: r for r in model["requirements"]}
    rows = original["rows"]
    sections = ["Overview"] + [f"A{i:02}" for i in range(1, 22)]
    counts = Counter(r["kind"] for r in rows)
    if counts != {"feature": 123, "journey": 5, "overview": 4, "conclusion": 1}:
        raise ValueError("Incomplete V5 source review")
    if list(dict.fromkeys(r["section"] for r in rows)) != sections:
        raise ValueError("V5 section sequence changed")
    leads = original["section_introductions"]
    if [r["section"] for r in leads] != sections[1:20]:
        raise ValueError("Missing V5 section introductions")
    if any(not re.fullmatch("[0-9a-f]{64}", r["source_sha256"]) for r in rows + leads):
        raise ValueError("Invalid source paragraph hash")
    content = ["# Artisan V5.0 source review", "",
               "The 22 July 2026 Word document is held privately. Its SHA-256 is "
               f"`{original['sha256']}`. The [matrix](../vendor-artisan-requirements-matrix.json) "
               "records each source paragraph hash over the UTF-8 text. Paragraphs count from one "
               "in document order, including empty paragraphs and excluding table cells.", "",
               "The 133 rows cover 123 feature bullets, five journeys, four overview paragraphs "
               "and the conclusion. The nineteen section introductions qualify their following rows. "
               "The section titles, journey headings, index and cover are organizational. "
               "Topics below summarize the scope. The original source stays outside this repository.", "",
               "The [backend matrix](../vendor-artisan-requirements-matrix.md) defines authority and limits. "
               "A mapped feature can depend on an external activation. The [staging report](final-backend-certification.md) "
               "explains how to verify every named check for a particular revision.", "",
               "| Paragraph | Section | Topic | Requirement groups | Tests |", "| --- | --- | --- | --- | --- |"]
    previous = 0
    for row in rows:
        number = row["paragraph"]
        if number <= previous or row["id"] != f"V5-P{number:03}":
            raise ValueError("Invalid V5 paragraph sequence")
        previous = number
        refs = row["requirements"]
        targets = {name: path for key in refs for name, path in groups[key].get("test_sources", {}).items()}
        named = verified_tests(row, tests)
        if not named or not named.items() <= targets.items():
            raise ValueError(f"Unmapped V5 test at {number}")
        links = ", ".join(f"[{name}](../../../{checkout_path(path)})" for name, path in named.items())
        content.append(f"| {number} | {row['section']} | {cell(row['topic'])} | {', '.join(refs)} | {links} |")
    return "\n".join(content) + "\n"


def render():
    model = json.loads(MATRIX.read_text(encoding="utf-8"))
    rows = model["requirements"]
    anchors, original = references(SPEC.read_text(encoding="utf-8"))
    trace = trace_index(model, anchors, original)
    tests = test_index()
    if set(anchors) != {r["id"] for r in rows} or len(rows) != len(anchors):
        raise ValueError("Specification and matrix IDs differ")
    total = sum(len(clauses(r)) for r in rows)
    out = ["# Vendor and Artisan backend evidence", "",
           f"The [working matrix]({MATRIX.name}) tracks {len(rows)} groups across 56 sections. "
           f"The source contains {total} review clauses under the splitting rules below. "
           "The [V5.0 source crosswalk](vendor-artisan/legacy-v5.md) maps all 21 earlier Artisan sections and the overview.", "",
           "The [clause index](vendor-artisan/acceptance-clauses.json) maps individual IDs to code, direct table and event references, handlers, access and scheduled work. "
           "Clauses inherit the group assessment until reviewed separately. Periods and semicolons separate clauses. "
           "Lists stay with their qualifiers. A linked test identifies a check to review. Its presence does not establish a pass. "
           "Use the [staging evidence instructions](vendor-artisan-staging.md) to collect results for one commit.", "",
           "## Process journeys", "", "| Journey | Status | Expected | Evidence | Named checks |", "|---|---|---|---|---|"]
    trace["journeys"] = {}
    if [row["id"] for row in model["journeys"]] != [f"J{i:02}" for i in range(1, 44)]:
        raise ValueError("Check journey order and completeness")
    for row in model["journeys"]:
        names = verified_tests(row, tests)
        if not names:
            raise ValueError(f"Missing journey evidence for {row['id']}")
        sections = []
        for part in row["sections"].split(","):
            span = [int(x) for x in re.findall(r"\d+", part)]
            sections.extend(range(span[0], span[-1]+1))
        files = list(dict.fromkeys(f for n in sections for f in model["section_sources"][str(n)]))
        trace["journeys"][row["id"]] = dict(row, implementation_files=files)
        named = "<br>".join(link(path, name) for name, path in names.items())
        out.append(f"| {row['id']} {cell(row['title'])} | {row['status']} | {cell(row['acceptance'])} | {cell(row['evidence'])} | {named} |")
    for section in range(1, 57):
        group = [r for r in rows if r["section"] == section]
        out.extend(["", f"## {section:02} · {group[0]['title']}", "", f"Owned by {group[0]['owner']}."])
        if original[section]:
            out.extend(["", "Earlier Artisan sections include " + ", ".join(original[section]) + "."])
        paths, checks = {}, {}
        out.extend(["", "| Group | Status | Source clauses | Code and checks | Evidence and remaining work |",
                    "|---|---|---|---|---|"])
        for row in group:
            number, line = anchors[row["id"]]
            if not line.endswith(row["requirement"]):
                raise ValueError(f"Source wording changed at {row['id']}")
            src = f"[{row['id']}](../specifications/{SPEC.name}#L{number})"
            refs = []
            for path in row["code_path"].split(";"):
                path = path.strip()
                paths.setdefault(path, f"C{len(paths)+1}")
                refs.append(paths[path])
            names = verified_tests(row, tests)
            for name, path in names.items():
                key = checks.setdefault((name, path), f"T{len(checks)+1}")
                refs.append(key)
            if not names:
                path = row["test_name"]
                if not (ROOT / checkout_path(path)).is_file():
                    raise ValueError(f"Missing check {path}")
                refs.append(link(path, Path(path).name))
            children = trace["requirements"][row["id"]]["clauses"]
            parts = "<br>".join(f"**{ident.rsplit('.',1)[1]}** {cell(child['text'])}" +
                                (f" ({child['status']})" if "evidence" in child else "")
                                for ident, child in children.items())
            out.append(f"| {src} | {row['status']} | {parts} | {', '.join(refs)} | {cell(row['evidence'])} |")
        out.append("")
        out.extend(f"- {key} {link(path, path)}" for path, key in paths.items())
        out.extend(f"- {key} {link(path, name)}" for (name, path), key in checks.items())
    print(f"{total} source clauses in {len(rows)} groups, {dict(Counter(r['status'] for r in rows))}")
    index = DOC / "vendor-artisan/acceptance-clauses.json"
    return {DOC / "vendor-artisan/legacy-v5.md": legacy_report(model, tests),
            OUT: "\n".join(out) + "\n", index: json.dumps(trace, indent=2, ensure_ascii=False) + "\n"}


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--check", action="store_true")
    args = parser.parse_args()
    for path, body in render().items():
        if args.check:
            if not path.exists() or path.read_text(encoding="utf-8") != body:
                raise SystemExit(f"Regenerate {path.name} with python scripts/contracts/render_provider_matrix.py")
        else:
            path.write_text(body, encoding="utf-8", newline="\n")
