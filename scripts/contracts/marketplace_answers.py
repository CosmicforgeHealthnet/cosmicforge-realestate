"""Describes the answers of Marketplace operations that pass on records of other
services, from what the real services answered in the process tests.

  python scripts/contracts/marketplace_answers.py <call log>...

It writes contracts/registry/marketplace-answers.json, from which the public
contract is generated. Operations with a Go type or a registry of their own keep
that one. A field is required when every recorded answer had it and no service
declares it "omitempty". A list that stayed empty is described only when the
services declare it as text. scripts/closure/exercised.py --check holds the result
against each new run, so that an answer that changes is noticed.
"""
import collections
import json
import pathlib
import re
import sys

import yaml

ROOT = pathlib.Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT / "scripts/closure"))
import exercised  # noqa: E402

OUT = ROOT / "contracts/registry/marketplace-answers.json"
UUID = re.compile(r"^(?:[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12})$")
TIME = re.compile(r"^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(\.\d+)?(Z|[+-]\d\d:\d\d)$")
DATE = re.compile(r"^\d{4}-\d\d-\d\d$")
# Objects whose names are data: keys chosen by a seller, a code or an identifier.
TEXTS = {}
OPEN = {"attributes", "options", "schema", "metadata", "fields", "facets", "filters", "values", "waste_by_lot", "data"}


def optional():
    """Names that some service leaves out when they are empty."""
    found = set()
    for base in ("services", "shared"):
        for f in (ROOT / base).rglob("*.go"):
            if not f.name.endswith("_test.go"):
                found.update(re.findall(r'json:"(\w+),(?:omitempty|omitzero)', f.read_text()))
    return found


def texts():
    """Lists that every service declares as a list of text or of identifiers."""
    found = collections.defaultdict(set)
    for base in ("services", "shared"):
        for f in (ROOT / base).rglob("*.go"):
            if not f.name.endswith("_test.go"):
                for kind, name in re.findall(r'\[\]([\w.]+)\s+`json:"(\w+)', f.read_text()):
                    found[name].add(kind)
    return {n: {"type": "string", **({"format": "uuid"} if k == {"ids.ID"} else {})} for n, k in found.items() if k in ({"string"}, {"ids.ID"})}


class Shape:
    """What the values of one place had in common."""

    def __init__(self):
        self.objects, self.kinds, self.null = 0, set(), False
        self.fields, self.seen, self.item, self.texts, self.hidden = {}, collections.Counter(), None, set(), False

    def add(self, v):
        if v is None:
            self.null = True
        elif isinstance(v, bool):
            self.kinds.add("boolean")
        elif isinstance(v, int):
            self.kinds.add("integer")
        elif isinstance(v, float):
            self.kinds.add("number")
        elif isinstance(v, str):
            self.kinds.add("string")
            if v == "REMOVED":
                self.hidden = True
            elif len(self.texts) < 400:
                self.texts.add(v)
        elif isinstance(v, list):
            self.kinds.add("array")
            for x in v:
                self.item = self.item or Shape()
                self.item.add(x)
        else:
            self.kinds.add("object")
            self.objects += 1
            for k, x in v.items():
                self.fields.setdefault(k, Shape()).add(x)
                self.seen[k] += 1

    def schema(self, name, loose):
        if "number" in self.kinds:
            self.kinds.discard("integer")
        if len(self.kinds) != 1:
            return {}  # never a value, or of more than one kind: anything
        kind = next(iter(self.kinds))
        out = {"type": kind}
        if kind == "string" and self.texts and not self.hidden:
            for form, look in (("uuid", UUID), ("date-time", TIME), ("date", DATE)):
                if all(look.match(t) for t in self.texts):
                    out["format"] = form
        if kind == "array":
            out["items"] = self.item.schema(name, loose) if self.item else TEXTS.get(name, {})
        if kind == "object":
            keys = list(self.fields)
            if name in OPEN or keys and all(UUID.match(re.sub(r"^[a-z]+-", "", k, count=1) if len(k) > 36 else k) or re.fullmatch(r"[A-Z][A-Z0-9_]+", k) for k in keys):
                every = Shape()
                for s in self.fields.values():
                    every.merge(s)
                out["additionalProperties"] = every.schema("", loose) if len(every.kinds) == 1 and every.kinds != {"object"} else True
            else:
                out["properties"] = {k: self.fields[k].schema(k, loose) for k in sorted(keys)}
                must = [k for k in sorted(keys) if self.objects > 1 and self.seen[k] == self.objects and k not in loose]
                if must:
                    out["required"] = must
        if self.null:
            out["type"] = [kind, "null"]
        return out

    def merge(self, other):
        self.objects += other.objects
        self.seen += other.seen
        self.kinds |= other.kinds
        self.null |= other.null
        self.hidden |= other.hidden
        self.texts |= other.texts
        for k, s in other.fields.items():
            self.fields.setdefault(k, Shape()).merge(s)
        if other.item:
            self.item = self.item or Shape()
            self.item.merge(other.item)


def main():
    contract = yaml.load(exercised.CONTRACT.read_text(), Loader=yaml.CSafeLoader)
    own = {(o["method"], o["path"]) for o in json.loads((ROOT / "contracts/registry/marketplace.json").read_text())["operations"] if o.get("response")}
    find, ops, shapes = exercised.finder(contract["paths"]), exercised.operations(contract["paths"]), collections.defaultdict(Shape)
    for c in exercised.read(sys.argv[1:], []):
        name = find(c["method"], c["path"])
        if c["layer"] != "gateway" or not name or c["status"] not in ops[name].success or not isinstance(c.get("response"), dict):
            continue
        method, path = name.split(" ")
        short = path.removeprefix(exercised.PREFIX)
        if (method, short) not in own and not short.startswith("/professional-services") and "data" in c["response"]:
            shapes[f"{method} {short}"].add(c["response"]["data"])
    TEXTS.update(texts())
    loose, known = optional(), json.loads(OUT.read_text()) if OUT.exists() else {}
    # An operation that these logs do not hold keeps what is known of it.
    known.update({name: s.schema("", loose) for name, s in shapes.items()})
    OUT.write_text(json.dumps(dict(sorted(known.items())), indent=1, sort_keys=True) + "\n")
    print(len(shapes), "answers described,", len(known), "in all")


if __name__ == "__main__":
    main()
