#!/usr/bin/env python3
"""Collects `go test -json` logs into docs/.../test-results.json.

    results.py <commit> <suite>=<log> [<suite>=<log> ...]

A test counts once per suite. "fail" and "skip" are kept, never dropped.
"""
import json
import pathlib
import subprocess
import sys

ROOT = pathlib.Path(__file__).resolve().parents[2]
OUT = ROOT / "docs/implementation/professional-services/test-results.json"


def main():
    if len(sys.argv) < 3:
        sys.exit(__doc__)
    commit = subprocess.check_output(["git", "-C", str(ROOT), "rev-parse", "--verify", sys.argv[1] + "^{commit}"], text=True).strip()
    suites = {}
    for arg in sys.argv[2:]:
        suite, log = arg.split("=", 1)
        entry = suites.setdefault(suite, {"totals": {}, "packages": {}, "tests": {}})
        for line in open(log):
            try:
                event = json.loads(line)
            except ValueError:
                continue
            action, test, package = event.get("Action"), event.get("Test"), event.get("Package", "").rsplit("cosmicforge-realestate/", 1)[-1]
            if action not in ("pass", "fail", "skip"):
                continue
            if test is None:
                entry["packages"][package] = action
                continue
            entry["totals"][action] = entry["totals"].get(action, 0) + 1
            if "/" not in test:
                entry["tests"].setdefault(test, {})[package] = [action, event.get("Elapsed", 0)]
    OUT.write_text(json.dumps({"commit": commit, "suites": suites}, indent=1, sort_keys=True) + "\n")
    for suite, entry in suites.items():
        print(suite, entry["totals"], "packages", {a: list(entry["packages"].values()).count(a) for a in set(entry["packages"].values())})


if __name__ == "__main__":
    main()
