"""Turns call logs of test runs into the list of exercised Marketplace operations.

Run the tests with CF_CALL_LOG=<file>, then: python scripts/closure/exercised.py <file>...
An operation is answered when a test received a success, and refused when a
test received a refusal from it. Other operations of the list keep their line.
"""
import collections
import pathlib
import re
import sys

import yaml

ROOT = pathlib.Path(__file__).resolve().parents[2]
OUT = ROOT / "docs/implementation/ownesto-marketplace/exercised-operations.csv"
METHODS = ("get", "post", "put", "patch", "delete")


def patterns():
    paths = yaml.safe_load((ROOT / "contracts/public/openapi/marketplace.yaml").read_text())["paths"]
    # A fixed word wins over a parameter in the same place.
    for path in sorted(paths, key=lambda p: (p.count("{"), p)):
        yield re.compile(re.sub(r"\\\{[^}]+\\\}", "[^/]+", re.escape(path)) + "$"), path, {m.upper() for m in METHODS if m in paths[path]}


if __name__ == "__main__":
    known, seen = list(patterns()), collections.defaultdict(lambda: [set(), set()])
    for name in sys.argv[1:]:
        for line in open(name):
            method, path, status, test = line.split()
            if not path.startswith("/api/v1/marketplace/"):
                continue
            hit = next((p for look, p, methods in known if method in methods and look.match(path)), None)
            if hit:
                seen[f"{method} {hit}"][0 if status < "400" else 1].add(test)
    lines = ["operation,answered_in,refused_in"]
    for _, path, methods in sorted(known, key=lambda k: k[1]):
        for method in sorted(methods):
            good, bad = seen[f"{method} {path}"]
            lines.append(f"{method} {path},{' '.join(sorted(good - {'-'})[:6])},{' '.join(sorted(bad - {'-'})[:4])}")
    OUT.write_text("\n".join(lines) + "\n")
    done = [x.split(",") for x in lines[1:]]
    print(len(done), "operations,", sum(bool(x[1]) for x in done), "answered,", sum(bool(x[2]) for x in done), "refused a wrong call")
    print("\n".join(x[0] for x in done if not x[1]))
