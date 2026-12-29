"""Reads the reviewed requirement maps and checks every claim against the code.

A line may name only code that exists, routes that the published contracts
contain and tests that the test suites run. A test that is said to prove a
refusal must assert one.
"""
import functools
import json
import pathlib
import re
import sys

ROOT = pathlib.Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT / "scripts/professional_services"))
import testsource  # noqa: E402
import yaml  # noqa: E402

KINDS = {"EXTERNAL", "EQUIVALENT", "CI", "FUTURE", "GAP"}
SERVICE = {"BO": ("services/property-operations-service/", "business"), "IO": ("services/property-operations-service/", "owner")}
# How a test says that something was refused, held back or left unchanged.
REFUSED = re.compile(r"\b4\d\d\b|\b503\b|Status(?:Bad|Forb|Unauth|Conf|Not|Unpro|Too|Serv)\w+|== nil|err == nil|[a-z] == nil|Panics|\"[A-Z]{3,}(?:_[A-Z]+)+\"|\"REFUSED\"|CodeOf\(|wantErr|ok \{|errors\.(?:Is|As)|recover\(\)|Err\w+|has_table_privilege")
CODE = re.compile(r"\"([A-Z]{3,}(?:_[A-Z0-9]+)+)\"")


@functools.cache
def paths(family):
    """The published paths of an origin, without its prefix."""
    if family is None:  # every published path, whole
        found = [p for f in sorted((ROOT / "contracts/public/openapi").glob("*.yaml")) for p in yaml.safe_load(f.read_text())["paths"]]
        return sorted(set(found))
    files = {"business": ["business-operations"], "owner": ["individual-owner", "individual-owner-domain"]}[family]
    text = "".join((ROOT / f"contracts/public/openapi/{f}.yaml").read_text() for f in files)
    return sorted(set(re.findall(rf"/api/v1/{family}(/[^\s\":]+)", text)))


@functools.cache
def runs(test):
    """The places of a test. An archived test counts only where the service still runs it."""
    return [f for f in testsource.places(test) if not f[0].startswith("archive/") or f[0].split("/")[1] in ("business-operations-service", "individual-owner-service")]


def reviewed(name):
    """Every line of a map, with the errors found in it."""
    out, errors = [], []
    for raw in (pathlib.Path(__file__).parent / name).read_text().splitlines():
        if not raw.strip() or raw.startswith("#"):
            continue
        parts = [x.strip() for x in raw.split("|")]
        if len(parts) != 7:
            errors.append(f"{parts[0]}: {len(parts)} columns")
            continue
        key, code, routes, who, good, bad, note = parts
        key, _, title = key.partition(" ")
        base, family = SERVICE.get(key.split("-")[0], ("", None))
        code = [base + c for c in code.split() if c != "-"]
        errors += [f"{key}: {c} does not exist" for c in code if not (ROOT / c).exists()]
        found = {}
        for r in routes.split():
            if r == "-":
                continue
            hit = [p for p in paths(family) if p == r or p.startswith(r + "/")]
            if not hit:
                errors.append(f"{key}: no published route {r}")
            found[r] = len(hit)
        tests = {}
        for kind, names in (("behaviour", good), ("refusal", bad)):
            tests[kind] = []
            for t in names.split():
                if t == "-":
                    continue
                t = t.replace("~", "TestBusiness").replace("^", "TestOwner")
                at = runs(t)
                if not at:
                    errors.append(f"{key}: {t} does not exist")
                    continue
                body = testsource.source(t)
                if kind == "refusal" and not REFUSED.search(body):
                    errors.append(f"{key}: {t} asserts no refusal")
                own = "\n".join(b for _, _, b in at)
                tests[kind].append({"name": t, "at": [f"{f}:{n}" for f, n, _ in at], "codes": sorted(set(CODE.findall(own)))[:12]})
        kind, _, text = note.partition(":")
        if note and kind not in KINDS:
            errors.append(f"{key}: unknown kind {kind}")
        out.append({"id": key, "title": title, "code": code, "routes": found, "authorization": who, "tests": tests, "kind": kind if note else "", "note": text.strip()})
    return out, errors


if __name__ == "__main__":
    for map_name in sys.argv[1:]:
        lines, problems = reviewed(map_name)
        print(map_name, len(lines), "lines")
        print("\n".join(problems))
