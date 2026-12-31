#!/usr/bin/env python3
"""Collects `go test -json` logs into docs/.../test-results.json.

    results.py <commit> <suite>=<log> [<suite>=<log> ...]

A test counts once per suite. "fail" and "skip" are kept, never dropped. The
file also names every test function of the reference commit that the tested
commit no longer has.
"""
import json
import pathlib
import re
import subprocess
import sys

ROOT = pathlib.Path(__file__).resolve().parents[2]
OUT = ROOT / "docs/implementation/professional-services/test-results.json"
BASE = "9947be9d92d82f2e1f3d6aa8b5138105e4d7ea0b"
# Tests that moved with the code they test. Each is named; one that is not at
# its new place still counts as removed.
MOVED = {
    "services/property-operations-service/internal/projectpayments/TestProjectControlledRelease": "shared/go/domainkit/projectcharge/TestProjectControlledRelease",
    "services/property-operations-service/internal/projectpayments/TestProjectOriginalInstrumentReadback": "shared/go/domainkit/projectcharge/TestProjectOriginalInstrumentReadback",
}


def functions(commit):
    """Test functions by directory. Archived modules are not built."""
    text = subprocess.check_output(["git", "-C", str(ROOT), "grep", "-E", "--heading", "^func (Test|Fuzz|Example)[A-Za-z0-9_]*[(]", commit, "--", "*_test.go", ":!archive"], text=True)
    head, out = "", set()
    for line in text.splitlines():
        if m := re.match(r"func (\w+)\(", line):
            out.add(str(pathlib.PurePosixPath(head).parent) + "/" + m[1])
        elif line:
            head = line.split(":", 1)[1]
    return {t for t in out if not t.endswith("/TestMain")}


def inventory(commit):
    """Compares the test functions with those of the reference commit."""
    before, after = functions(BASE), functions(commit)
    gone = before - after
    moved = {t: MOVED[t] for t in sorted(gone) if MOVED.get(t) in after}
    return {"reference": BASE, "before": len(before), "after": len(after), "moved": moved, "removed": sorted(gone - set(moved))}


def read(log, entry):
    """Adds one `go test -json` log to a suite entry."""
    with open(log) as lines:
        for line in lines:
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


def main():
    if len(sys.argv) < 3:
        sys.exit(__doc__)
    commit = subprocess.check_output(["git", "-C", str(ROOT), "rev-parse", "--verify", sys.argv[1] + "^{commit}"], text=True).strip()
    suites = {}
    for arg in sys.argv[2:]:
        suite, log = arg.split("=", 1)
        read(log, suites.setdefault(suite, {"totals": {}, "packages": {}, "tests": {}}))
    OUT.write_text(json.dumps({"commit": commit, "inventory": inventory(commit), "suites": suites}, indent=1, sort_keys=True) + "\n")
    for suite, entry in suites.items():
        print(suite, entry["totals"], "packages", {a: list(entry["packages"].values()).count(a) for a in set(entry["packages"].values())})


if __name__ == "__main__":
    main()
