#!/usr/bin/env python3
"""Render docs/implementation/property-manager-requirements-matrix.md from its JSON source.

The JSON file is the source of truth; edit it, then run:
    python scripts/contracts/render_pm_requirements_matrix.py [--check]
--check exits non-zero if the Markdown is out of date (for CI).
"""
import json
import sys
from collections import Counter
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
SRC = ROOT / "docs/implementation/property-manager-requirements-matrix.json"
OUT = ROOT / "docs/implementation/property-manager-requirements-matrix.md"
COLS = ["id", "section", "workstream", "owning_service", "behavior", "code", "table", "api",
        "event", "worker", "security", "named_test", "test_level", "status", "dependency"]


def cell(v: str) -> str:
    return (v or "").replace("|", "\\|").replace("\n", " ")


def render(data: dict) -> str:
    rows = data["rows"]
    counts = Counter(r["status"] for r in rows)
    out = [
        "# Property Manager — requirements matrix",
        "",
        f"Generated from `{SRC.relative_to(ROOT).as_posix()}` by "
        "`scripts/contracts/render_pm_requirements_matrix.py`. Do not edit by hand.",
        "",
        f"Specification: `{data['spec']}` · Baseline `{data['baseline_sha'][:7]}`",
        "",
        "## Status summary",
        "",
        "| Status | Meaning | Rows |",
        "|---|---|---|",
    ]
    for s, meaning in data["statuses"].items():
        out.append(f"| {s} | {meaning} | {counts.get(s, 0)} |")
    out += [f"| **Total** | | **{len(rows)}** |", "", "## Requirements", "",
            "| " + " | ".join(COLS) + " |", "|" + "---|" * len(COLS)]
    for r in rows:
        out.append("| " + " | ".join(cell(r.get(c, "")) for c in COLS) + " |")
    return "\n".join(out) + "\n"


def main() -> int:
    data = json.loads(SRC.read_text(encoding="utf-8"))
    unknown = {r["status"] for r in data["rows"]} - set(data["statuses"])
    if unknown:
        print(f"unknown status values: {sorted(unknown)}", file=sys.stderr)
        return 1
    ids = [r["id"] for r in data["rows"]]
    dupes = {i for i in ids if ids.count(i) > 1}
    if dupes:
        print(f"duplicate requirement ids: {sorted(dupes)}", file=sys.stderr)
        return 1
    text = render(data)
    if "--check" in sys.argv:
        if not OUT.exists() or OUT.read_text(encoding="utf-8").replace("\r\n", "\n") != text:
            print(f"{OUT} is out of date; run {Path(__file__).name}", file=sys.stderr)
            return 1
        return 0
    OUT.write_text(text, encoding="utf-8", newline="\n")
    return 0


if __name__ == "__main__":
    sys.exit(main())
