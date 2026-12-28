"""Verify the Property Operations scope and render its requirement and journey register."""

import argparse
import hashlib
import json
from pathlib import Path
import re
import subprocess
import sys

if __package__:
    from .property_operations_trace import BUSINESS_MAP, OWNER_MAP, enrich, fingerprint
else:
    from property_operations_trace import BUSINESS_MAP, OWNER_MAP, enrich, fingerprint

ROOT = Path(__file__).resolve().parents[2]
REPORTS = Path("docs/implementation/property-operations-consolidation")
MATRIX = REPORTS / "requirement-regression-matrix.json"
VIEW = REPORTS / "requirement-regression-matrix.md"
BASELINE = "12ede77a2df4c784309bd038a1b513e91fbe387f"
MASTER = REPORTS / "master-plan.md"
OWNER = Path(
    "docs/product/individual-owner/"
    "CosmicForge_Real_Estate_Individual_Owner_Backend_Implementation_Spec_v1.0.txt"
)
BUSINESS = Path(
    "docs/specifications/CosmicForge_Business_Property_Operations_Full_Backend_Implementation_Spec_v1.0.md"
)
PM = Path("docs/implementation/property-manager-requirements-matrix.json")

# Review fields survive regeneration. A baseline result never closes a consolidated check.
REVIEW_FIELDS = {
    "status", "target_module", "legacy_operations", "target_operations", "entity_map",
    "migration_transform", "authorization", "consumer_impact", "positive_tests",
    "negative_tests", "evidence",
}
STATUSES = {"OPEN", "BASELINE_PRESENT", "IN_PROGRESS", "DONE", "EXTERNAL_PENDING"}


def source(path):
    if path == MASTER:
        return (ROOT / path).read_bytes()
    result = subprocess.run(
        ["git", "show", f"{BASELINE}:{path.as_posix()}"],
        cwd=ROOT, capture_output=True, check=True,
    )
    return result.stdout


def text_source(path):
    return source(path).decode("utf-8-sig")


def linked(path, line):
    return {"path": path.as_posix(), "line": line}


def pending(id_, description, path, line, status="OPEN", **metadata):
    return {
        "id": id_,
        "description": description,
        "source": linked(path, line),
        **metadata,
        "status": status,
        "target_module": None,
        "legacy_operations": [],
        "target_operations": [],
        "entity_map": [],
        "migration_transform": None,
        "authorization": None,
        "consumer_impact": [],
        "positive_tests": [],
        "negative_tests": [],
        "evidence": [],
    }


def master_register():
    workstreams, journeys = [], []
    for line, item in enumerate(text_source(MASTER).splitlines(), 1):
        m = re.fullmatch(r"### (PO-\d{2}) (.+)", item)
        if m:
            workstreams.append(pending(*m.groups(), MASTER, line))
        m = re.fullmatch(r"(POJ-\d{2}) (.+)", item)
        if m:
            journeys.append(pending(*m.groups(), MASTER, line))
    for rows, size, prefix in [(workstreams, 14, "PO"), (journeys, 46, "POJ")]:
        if [row["id"] for row in rows] != [f"{prefix}-{i:02}" for i in range(1, size + 1)]:
            raise ValueError(f"{prefix} scope and checklist IDs are incomplete")
    return workstreams, journeys


def owner_register():
    lines = text_source(OWNER).splitlines()
    sections = {}
    for number, item in enumerate(lines, 1):
        match = re.fullmatch(r"\s{0,6}(\d{1,2})\. ([A-Z\x60].+)", item)
        if match and int(match[1]) == len(sections) and int(match[1]) <= 24:
            sections[int(match[1])] = (number, match[2])
    if set(sections) != set(range(25)):
        raise ValueError("Owner source sections changed at the pinned baseline")
    output = []
    for i, (start, name) in sections.items():
        end = sections.get(i + 1, (len(lines) + 1, ""))[0] - 1
        output.append(pending(f"IO-SEC-{i:02}", name, OWNER, start, "BASELINE_PRESENT", source_end=end))
    for number, item in enumerate(lines, 1):
        match = re.fullmatch(r"\s{0,6}13\.(\d{1,2}) (.+)", item)
        if match and 1 <= int(match[1]) <= 30:
            output.append(pending(f"IO-V5-{int(match[1]):02}", match[2], OWNER, number, "BASELINE_PRESENT"))
    if len(output) != 55:
        raise ValueError("Owner source feature headings have changed")
    return output


def business_register():
    output = []
    for number, item in enumerate(text_source(BUSINESS).splitlines(), 1):
        section = re.fullmatch(r"## (\d{1,2})\. (.+)", item)
        appendix = re.fullmatch(r"## (?:Implementation )?(Appendix|Annex) ([A-Z])\. (.+)", item)
        feature = re.fullmatch(r"### D\.(\d{1,2}) (.+)", item)
        if section:
            id_, name = f"BO-SEC-{int(section[1]):02}", section[2]
        elif appendix:
            id_, name = f"BO-{appendix[1].upper()}-{appendix[2]}", appendix[3]
        elif feature:
            id_, name = f"BO-D-{int(feature[1]):02}", feature[2]
        else:
            continue
        output.append(pending(id_, name, BUSINESS, number, "BASELINE_PRESENT"))
    ids = {x["id"] for x in output}
    if not {f"BO-SEC-{i:02}" for i in range(1, 28)} <= ids or not {f"BO-D-{i:02}" for i in range(1, 43)} <= ids:
        raise ValueError("Business source sections or Annex D features are incomplete")
    return output


def pm_register():
    text = text_source(PM)
    lines = {m[1]: text.count("\n", 0, m.start()) + 1 for m in re.finditer(r'"id": "([^"]+)"', text)}
    return [
        pending(
            f"PM-{item['id']}", item["behavior"], PM, lines[item["id"]], "BASELINE_PRESENT",
            original_status=item["status"], original_test_ref=item.get("named_test") or item.get("test_name") or item.get("test"),
        )
        for item in json.loads(text)["rows"]
    ]


def migrate_review(group, previous):
    for row in group:
        old = previous.get(row["id"])
        if old is not None:
            generated = old.get("source_trace", {}).get("generated", {})
            row.update({name: old[name] for name in REVIEW_FIELDS if name in old
                        and generated.get(name) != fingerprint(old[name])})
        if row["status"] not in STATUSES:
            raise ValueError(f"Unknown status at {row['id']}")
        if row["status"] == "DONE" and not row["evidence"]:
            raise ValueError(f"Completed row has no observed evidence at {row['id']}")
    return group


def closure_lines():
    sys.path.insert(0, str(ROOT / "scripts/closure"))
    import evidence
    return evidence.reviewed("property_operations.map")


def apply_closure_map(matrix, lines, errors):
    """The reviewed code, authority and tests of requirements that no journey names."""
    rows = {row["id"]: row for key in ("owner", "business") for row in matrix[key]}
    errors += [f"{line['id']}: unknown requirement" for line in lines if line["id"] not in rows]
    if errors:
        raise ValueError("\n".join(errors))
    for line in lines:
        row = rows[line["id"]]
        row["target_module"] = line["code"][0]
        row["authorization"] = line["authorization"]
        row["positive_tests"] = [t["name"] for t in line["tests"]["behaviour"]]
        row["negative_tests"] = [t["name"] for t in line["tests"]["refusal"]]
        row["evidence"] = [{"map": "scripts/closure/property_operations.map", "code": line["code"], "routes": line["routes"],
                            "kind": line["kind"], "note": line["note"]}]


def render(matrix):
    out = [
        "# Property Operations requirements and regression register",
        "",
        f"Source baseline `{BASELINE}`. The [machine-readable register]({MATRIX.name}) "
        "keeps source paths, row assessments and test evidence. Baseline coverage identifies existing behavior for "
        "retest through the new authority. Consolidation closes only with observed results.",
        "",
    ]
    for key, title in (
        ("workstreams", "Workstreams"), ("journeys", "Process journeys"),
        ("owner", "Individual Owner source groups"), ("business", "Business Operations source groups"),
        ("property_manager", "Property Manager source groups"),
    ):
        if key == "owner":
            overlay = matrix["retained_overlay"]
            out.extend([
                "## Reading source traces", "",
                "The source links below preserve the original IDs. The JSON register also links the pinned "
                "Owner coverage and Business closure tables. Property Manager retains its original named test text. "
                "Source security controls and dependencies describe historical requirements, including external "
                "providers. Activation and cutover need separate evidence.", "",
                "Operations count exact path shapes in the source service's contracts. A source route without a "
                "verb identifies the whole route group. Wildcards and fragments do not expand. Target operations "
                "include retained routes and only matching personal or business views published in the canonical "
                "public contract. Each request still requires its own live authorization. Table counts include "
                "exact declared relations in the [origin ledger](source-database-catalogue.v1.jsonl) or "
                "[Manager catalogue](../property-manager-database-catalogue.md).", "",
                "The test column counts uniquely located declarations outside the two archived service trees. "
                "See source_trace in JSON for paths, reviewed selections, archived suites and unresolved names. "
                "A named test shows where to look. A journey link requires an exact name in one completed "
                "journey, preserves that journey's positive or negative classification and covers only its "
                "recorded scenario. Zero means no verified mapping in this register. Existing assessments take "
                "precedence over generated values.", "",
                f"The [Backend job](../../../{overlay['workflow']}) uses a [temporary Go overlay](../../../{overlay['runner']}) "
                "to run the original integration sources in retained packages. See retained_overlay in JSON for "
                "the complete input inventory and source_trace.overlay_declarations for unambiguous row matches. "
                "Overlay counts include named declarations already present in the retained tree. Do not add "
                "the two counts or infer a pass from inclusion. Tagged cases require separate execution.", "",
            ])
            for origin, spec in overlay["packages"].items():
                out.append(f"- {origin.title()} has {len(spec['ordinary'])} ordinary declarations in "
                           f"`{spec['package']}`.")
                for test, details in spec["requires_build_tag"].items():
                    out.append(f"  - [`{test}`](../../../{details['archive']}) requires "
                               f"`{details['build_constraint']}`.")
            out.append("")
        traced = key in ("owner", "business", "property_manager")
        out.extend([f"## {title}", ""])
        if traced:
            out.extend([
                "| ID | Requirement | Status | Operations | Tables | Tests | Ordinary overlay | Related journeys |",
                "| --- | --- | --- | ---: | ---: | ---: | ---: | --- |",
            ])
        else:
            out.extend(["| ID | Requirement | Status |", "| --- | --- | --- |"])
        for row in matrix[key]:
            ref = row["source"]
            path = "../../../" + ref["path"]
            name = row["description"].replace("|", r"\|").replace("\n", " ")
            line = f"| [{row['id']}]({path}#L{ref['line']}) | {name} | {row['status']} |"
            if traced:
                tests = row["source_trace"].get("named_tests", {})
                entries = row["source_trace"].get("overlay_declarations", {})
                ordinary = sum("build_constraint" not in entry for entry in entries.values())
                journeys = sorted({item["journey"] for item in row["evidence"] if "journey" in item})
                references = ", ".join(f"[{j}](#{j.lower()})" for j in journeys)
                line += (f" {len(row['legacy_operations'])} | {len(row['entity_map'])} | {len(tests)} |"
                         f" {ordinary} | {references or '—'} |")
            if key == "journeys":
                line = line.replace("| [", f'| <a id="{row["id"].lower()}"></a>[', 1)
            out.append(line)
        out.append("")
    return "\n".join(out).rstrip() + "\n"


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--check", action="store_true")
    args = parser.parse_args()
    path = ROOT / MATRIX
    existing = json.loads(path.read_text(encoding="utf-8")) if path.exists() else {}
    workstreams, journeys = master_register()
    lines, errors = closure_lines()
    # The map is the review of its rows, so nothing of an earlier run is kept for them.
    mapped = {line["id"] for line in lines}
    for key in ("owner", "business"):
        existing[key] = [row for row in existing.get(key, []) if row["id"] not in mapped]
    matrix = {
        "baseline_sha": BASELINE,
        "source_sha256": {file.as_posix(): hashlib.sha256(source(file)).hexdigest()
                          for file in (MASTER, OWNER, BUSINESS, PM, OWNER_MAP, BUSINESS_MAP)},
        **{
            key: migrate_review(rows, {r["id"]: r for r in existing.get(key, [])})
            for key, rows in (
                ("workstreams", workstreams), ("journeys", journeys), ("owner", owner_register()),
                ("business", business_register()), ("property_manager", pm_register()),
            )
        },
    }
    enrich(ROOT, ROOT / REPORTS, matrix, text_source, PM)
    apply_closure_map(matrix, lines, errors)
    ids = [row["id"] for group in matrix.values() if isinstance(group, list) for row in group]
    if len(ids) != len(set(ids)):
        raise ValueError("Requirement identifier repeated")
    for destination, content in (
        (path, json.dumps(matrix, ensure_ascii=False, indent=2) + "\n"),
        (ROOT / VIEW, render(matrix)),
    ):
        if args.check:
            if not destination.exists() or destination.read_text(encoding="utf-8") != content:
                raise SystemExit(f"Regenerate {destination.name}")
        else:
            destination.write_text(content, encoding="utf-8", newline="\n")
    print(", ".join(f"{key}={len(rows)}" for key, rows in matrix.items() if isinstance(rows, list)))


if __name__ == "__main__":
    main()
