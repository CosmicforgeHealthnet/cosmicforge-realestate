"""Trace v1.1 requirements to their source clauses, implementation and tests."""
import argparse
from collections import defaultdict, Counter
import json
from pathlib import Path
import re

ROOT = Path(__file__).resolve().parents[2]
DOC = ROOT / "docs/implementation"
MATRIX = DOC / "vendor-artisan-requirements-matrix.json"
SPEC = ROOT / "docs/specifications/vendor-artisan-master-backend-v1.1.md"
OUT = DOC / "vendor-artisan-requirements-matrix.md"


def test_index():
    found = defaultdict(list)
    for tree in ("services", "gateway", "tests/e2e", "shared/go"):
        for path in sorted((ROOT / tree).rglob("*_test.go")):
            for name in re.findall(r"^func (Test\w+)\(", path.read_text(encoding="utf-8"), re.M):
                found[name].append(path.relative_to(ROOT).as_posix())
    return found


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
    return f"[{label}](../../{path})"


def render():
    model = json.loads(MATRIX.read_text(encoding="utf-8"))
    rows = model["requirements"]
    anchors, original = references(SPEC.read_text(encoding="utf-8"))
    tests = test_index()
    if set(anchors) != {r["id"] for r in rows} or len(rows) != len(anchors):
        raise ValueError("Specification and matrix IDs differ")
    total = sum(len(clauses(r)) for r in rows)
    out = ["# Vendor and Artisan backend evidence", "",
           f"The [working matrix]({MATRIX.name}) tracks {len(rows)} groups across 56 sections. "
           f"The source contains {total} review clauses under the splitting rules below. "
           "Annex E identifies 21 earlier Artisan sections. Its crosswalk is limited to the source supplied in v1.1.", "",
           "Each clause retains the status and evidence of its parent. Periods and semicolons separate clauses. "
           "Lists stay with their qualifiers. A linked test identifies a check to review. Its presence does not establish a pass. "
           "Use the [staging evidence instructions](vendor-artisan-staging.md) to collect results for one commit.", "",
           "## Process journeys", "", "| Journey | Status | Expected | Evidence |", "|---|---|---|---|"]
    for row in model["journeys"]:
        out.append(f"| {row['id']} {cell(row['title'])} | {row['status']} | {cell(row['acceptance'])} | {cell(row['evidence'])} |")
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
            names = list(dict.fromkeys(re.findall(r"\bTest\w+", row["test_name"])))
            for name in names:
                if len(tests[name]) != 1:
                    raise ValueError(f"Check named test {name} for {row['id']}")
                checks.setdefault(name, (f"T{len(checks)+1}", tests[name][0]))
                refs.append(checks[name][0])
            expected = {name: tests[name][0] for name in names}
            if row.get("test_sources", {}) != expected:
                raise ValueError(f"Stale requirement evidence map for {row['id']}")
            if not names:
                path = row["test_name"]
                if not (ROOT / path).is_file():
                    raise ValueError(f"Missing check {path}")
                refs.append(link(path, Path(path).name))
            parts = "<br>".join(f"**{idx}** {cell(s)}" for idx, s in enumerate(clauses(row), 1))
            out.append(f"| {src} | {row['status']} | {parts} | {', '.join(refs)} | {cell(row['evidence'])} |")
        out.append("")
        out.extend(f"- {key} {link(path, path)}" for path, key in paths.items())
        out.extend(f"- {key} {link(path, name)}" for name, (key, path) in checks.items())
    print(f"{total} source clauses in {len(rows)} groups, {dict(Counter(r['status'] for r in rows))}")
    return "\n".join(out) + "\n"


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--check", action="store_true")
    args = parser.parse_args()
    body = render()
    if args.check:
        if not OUT.exists() or OUT.read_text(encoding="utf-8") != body:
            raise SystemExit("Run python scripts/contracts/render_provider_matrix.py")
    else:
        OUT.write_text(body, encoding="utf-8", newline="\n")
