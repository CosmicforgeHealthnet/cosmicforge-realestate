"""Says what automated tests really did with every public Marketplace operation.

Run the tests with CF_CALL_LOG=<file>, then

  python scripts/closure/exercised.py <call log>...            writes the evidence
  python scripts/closure/exercised.py --check <call log>...    fails on a gap

An operation is proved when a test received its documented success through the
real gateway from the real services. A success of the service alone, where other
services are doubles, is kept apart and is not enough. Every answer is held
against the schema of the contract. With --results <go test -json file>..., calls
of tests that did not pass prove nothing.
"""
import argparse
import collections
import csv
import io
import json
import pathlib
import re
import sys

import jsonschema
import yaml

ROOT = pathlib.Path(__file__).resolve().parents[2]
CONTRACT = ROOT / "contracts/public/openapi/marketplace.yaml"
OUT = ROOT / "docs/implementation/ownesto-marketplace/exercised-operations.csv"
# Operations that cannot succeed without somebody outside: "METHOD path": reason.
EXCLUSIONS = ROOT / "scripts/closure/marketplace_exclusions.json"
METHODS = ("get", "post", "put", "patch", "delete")
PREFIX = "/api/v1/marketplace"


class Operation:
    def __init__(self, method, path, spec):
        self.name, self.path, self.spec = f"{method.upper()} {path}", path, spec
        self.good, self.alone, self.bad = collections.Counter(), collections.Counter(), collections.Counter()
        self.statuses, self.problems = collections.Counter(), {}

    @property
    def success(self):
        return {int(s) for s in self.spec["responses"] if s.startswith("2")}

    def schema(self, kind):
        """The JSON schema of the request, or of the answer with a status."""
        if kind == "request":
            return self.spec.get("requestBody", {}).get("content", {}).get("application/json", {}).get("schema")
        answer = self.spec["responses"].get(str(kind)) or self.spec["responses"]["default"]
        return answer.get("content", {}).get("application/json", {}).get("schema")


def operations(paths):
    return {op.name: op for path, item in paths.items() for m, spec in item.items() if m in METHODS for op in [Operation(m, path, spec)]}


def finder(paths):
    # A fixed word wins over a parameter in the same place.
    known = [(re.compile(re.sub(r"\\\{[^}]+\\\}", "[^/]+", re.escape(p)) + "$"), p) for p in sorted(paths, key=lambda p: (p.count("{"), p))]
    cache = {}

    def find(method, path):
        if (method, path) not in cache:
            cache[method, path] = next((f"{method} {p}" for look, p in known if look.match(path) and method.lower() in paths[p]), None)
        return cache[method, path]
    return find


def modern(schema):
    """OpenAPI 3.0's nullable, said in JSON Schema."""
    if isinstance(schema, list):
        return [modern(s) for s in schema]
    if not isinstance(schema, dict):
        return schema
    out = {k: modern(v) for k, v in schema.items() if k != "nullable"}
    return {"anyOf": [out, {"type": "null"}]} if schema.get("nullable") is True else out


def validator(schema, components):
    return jsonschema.Draft202012Validator({**modern(schema), "components": modern(components)})


def faults(check, body):
    """What is wrong with a body. Values that the recorder removed are not judged."""
    found = set()

    def leaves(errors):
        for e in errors:
            if e.instance == "REMOVED":
                continue
            if e.context:  # one of several shapes: report the nearest
                inner = [list(leaves(g)) for g in grouped(e.context)]
                if all(inner):
                    yield from min(inner, key=len)
            else:
                yield "/".join("*" if isinstance(p, int) else str(p) for p in e.absolute_path) + ": " + re.sub(r"'[^']{60,}'|\{.{60,}\}|\[.{60,}\]", "…", e.message)[:160]

    def grouped(errors):
        by = collections.defaultdict(list)
        for e in errors:
            by[e.schema_path[0]].append(e)
        return by.values()

    found.update(leaves(check.iter_errors(body)))
    return sorted(found)


def read(logs, results):
    passed = None
    if results:
        state = {}
        for name in results:
            for line in open(name):
                r = json.loads(line) if line.startswith("{") else {}
                if r.get("Test") and r.get("Action") in ("pass", "fail", "skip"):
                    state[r["Test"]] = r["Action"]
        passed = {t for t, s in state.items() if s == "pass"}
    for name in logs:
        for line in open(name):
            call = json.loads(line)
            if call["path"].startswith(PREFIX + "/") and (passed is None or call["test"] in passed):
                yield call


def judge(contract, logs, results):
    paths, ops = contract["paths"], operations(contract["paths"])
    find, checks, unknown = finder(paths), {}, collections.Counter()
    for c in read(logs, results):
        name = find(c["method"], c["path"])
        if not name:
            if c["status"] not in (404, 405):
                unknown[f"{c['method']} {c['path']} {c['status']}"] += 1
            continue
        op, status = ops[name], c["status"]
        op.statuses[status] += 1
        if status >= 400:
            op.bad[c["test"], status] += 1
        elif status in op.success:
            (op.good if c["layer"] == "gateway" else op.alone)[c["test"]] += 1
        else:
            op.problems.setdefault(f"status {status} is not in the contract", c["test"])
        if c["layer"] != "gateway":
            continue  # doubles may answer less than the real services do
        kinds = [(status, c.get("response"))] + ([("request", c.get("request"))] if status < 300 else [])
        for kind, body in kinds:
            schema = op.schema(kind)
            if body is None or schema is None:
                continue
            if (name, kind) not in checks:
                checks[name, kind] = validator(schema, contract.get("components", {}))
            for fault in faults(checks[name, kind], body):
                op.problems.setdefault(f"{kind} {fault}", c["test"])
    return ops, unknown


def names(counter, many):
    return " ".join(sorted({t if isinstance(t, str) else t[0] for t in counter} - {"-"})[:many])


def evidence(ops, excluded):
    out = io.StringIO()
    w = csv.writer(out, lineterminator="\n")
    w.writerow(["operation", "disposition", "answered_in", "answered_by_service_alone_in", "refused_in", "statuses", "calls"])
    for name, op in sorted(ops.items(), key=lambda x: (x[1].path, x[0])):
        state = "verified through the gateway" if op.good else "waits for somebody outside" if name in excluded else "NOT VERIFIED"
        w.writerow([name, state, names(op.good, 6), names(op.alone, 4), names(op.bad, 4), " ".join(map(str, sorted(op.statuses))), sum(op.good.values())])
    return out.getvalue()


def unsound(contract, ops):
    """What the contract itself must never have."""
    seen = collections.defaultdict(list)
    for name, op in ops.items():
        seen[op.spec.get("operationId")].append(name)
        if not op.spec.get("tags"):
            yield f"{name}: has no tag"
        for status in op.success - {204}:
            shape = (op.schema(status) or {}).get("properties", {}).get("data", {})
            if shape in ({}, {"type": "object"}):
                yield f"{name}: its answer {status} is not described"
    for key, named in seen.items():
        if not key or len(named) > 1:
            yield f"operationId {key} stands for {', '.join(named)}"


def lost(ops, excluded):
    """Where the committed evidence says something else than these tests do."""
    written = {r["operation"]: r["disposition"] for r in csv.DictReader(OUT.open())} if OUT.exists() else {}
    now = {r["operation"]: r["disposition"] for r in csv.DictReader(io.StringIO(evidence(ops, excluded)))}
    for name in sorted(written.keys() | now.keys()):
        if written.get(name) != now.get(name):
            yield f"{name}: the committed evidence says {written.get(name)}, these tests say {now.get(name)}"


def main():
    a = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    a.add_argument("logs", nargs="+")
    a.add_argument("--check", action="store_true", help="fail on a gap, write nothing")
    a.add_argument("--results", nargs="*", default=[])
    a.add_argument("--problems", action="store_true", help="print each difference from the contract")
    a = a.parse_args()
    contract = yaml.load(CONTRACT.read_text(), Loader=getattr(yaml, "CSafeLoader", yaml.SafeLoader))
    excluded = json.loads(EXCLUSIONS.read_text()) if EXCLUSIONS.exists() else {}
    ops, unknown = judge(contract, a.logs, a.results)
    errors = []
    for name, why in excluded.items():
        if name not in ops or not isinstance(why, str) or len(why) < 20:
            errors.append(f"{name}: an exclusion needs an operation that exists and a reason")
        elif ops[name].good:
            errors.append(f"{name}: succeeds, and may not be excluded")
        elif not ops[name].bad:
            errors.append(f"{name}: is excluded, and no test saw its refusal")
    missing = [n for n, op in ops.items() if not op.good and n not in excluded]
    wrong = {n: op.problems for n, op in ops.items() if op.problems}
    print(f"{len(ops)} operations: {sum(bool(o.good) for o in ops.values())} answered through the gateway, {sum(bool(o.alone) and not o.good for o in ops.values())} only by the service alone,",
          f"{sum(bool(o.bad) for o in ops.values())} refused a wrong call, {len(excluded)} excluded, {len(missing)} missing, {len(wrong)} differ from the contract")
    for x in unknown:
        errors.append(f"{x}: not in the contract")
    errors += [f"{n}: no success through the gateway" for n in sorted(missing)]
    if a.problems or a.check:
        errors += [f"{n}: {p} ({t})" for n, ps in sorted(wrong.items()) for p, t in ps.items()]
    if a.check:
        errors += [*unsound(contract, ops), *lost(ops, excluded)]
    print("\n".join(errors))
    if a.check:
        sys.exit(bool(errors))
    OUT.write_text(evidence(ops, excluded))


if __name__ == "__main__":
    main()
