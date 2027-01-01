"""Writes a public contract as client generators read it.

  python scripts/contracts/client_view.py contracts/public/openapi/marketplace.yaml client.json

The contract also says which fields go together (if, not, oneOf of required
names). Validators need that; generators of Dart and other typed clients fail
on it or make a class per case. This view leaves only those conditions out and
says "or null" in the way of OpenAPI 3.0. Paths, fields, types, enumerations,
required fields, answers and headers are the same. Lists of dates or of an
enumeration are lists of text, and a list of open records has no type of its own.
"""
import json
import pathlib
import sys

import yaml

CONDITIONS = ("if", "then", "else", "not", "dependentRequired")
SHAPE = ("type", "properties", "items", "$ref", "enum", "const", "format", "additionalProperties", "anyOf", "oneOf", "allOf")


def describes(s):
    """Whether a schema gives a shape, or only a condition on one."""
    return isinstance(s, dict) and any(k in s for k in SHAPE) and not set(s) <= {"required", "properties", "if", "then", "else", "not"}


def plain(x, schema=False):
    if isinstance(x, list):
        return [plain(v, schema) for v in x]
    if not isinstance(x, dict):
        return x
    out = {}
    for k, v in x.items():
        if schema and k in CONDITIONS:
            continue
        if k == "properties" and schema:
            out[k] = {name: plain(s, True) for name, s in v.items()}
        elif k in ("responses", "paths", "examples", "example", "default", "enum"):
            out[k] = plain(v) if k in ("responses", "paths") else v
        else:
            out[k] = plain(v, schema or k in ("schema", "schemas"))
    if not schema:
        return out
    null = False
    for k in ("anyOf", "oneOf", "allOf"):
        if k in out:
            null |= {"type": "null"} in out[k]
            kept = [s for s in out[k] if describes(s) and s != {"type": "null"}]
            del out[k]
            if len(kept) == 1:
                out = {**kept[0], **out}
            elif kept and "properties" not in out:
                out[k] = kept
    if isinstance(out.get("type"), list):
        null |= "null" in out["type"]
        kinds = [t for t in out["type"] if t != "null"]
        del out["type"]
        if len(kinds) == 1:
            out["type"] = kinds[0]
    if "const" in out:
        out["enum"] = [out.pop("const")]
    if None in (out.get("enum") or []):
        out["enum"], null = [v for v in out["enum"] if v is not None], True
    if "enum" in out and "type" not in out:
        kinds = {type(v) for v in out["enum"]}
        out["type"] = {str: "string", bool: "boolean", int: "integer"}.get(kinds.pop(), "string") if len(kinds) == 1 else "string"
    if out.get("type") == "array":
        listed(out)
    if null:
        out["nullable"] = True
    return out


def listed(out):
    """Lists whose items generators name wrongly or cannot read."""
    item = out.get("items") or {}
    if item.get("type") == "string" and ("enum" in item or "format" in item):
        known = f"One of {', '.join(map(str, item['enum']))}." if "enum" in item else f"Each is a {item['format']}."
        out["items"] = {"type": "string", "description": known}
    elif "$ref" not in item and not any(item.get(k) for k in ("properties", "anyOf", "oneOf", "allOf", "items")) and item.get("type") in (None, "object"):
        # A list of open records: the client receives it as it came.
        del out["type"], out["items"]
        out["description"] = (out.get("description", "") + " A list of records.").strip()


def main():
    source, target = map(pathlib.Path, sys.argv[1:3])
    doc = plain(yaml.load(source.read_text(encoding="utf-8"), Loader=getattr(yaml, "CSafeLoader", yaml.SafeLoader)))
    doc["openapi"] = "3.0.3"
    doc.pop("webhooks", None)
    target.write_text(json.dumps(doc, indent=1) + "\n", encoding="utf-8")


if __name__ == "__main__":
    main()
