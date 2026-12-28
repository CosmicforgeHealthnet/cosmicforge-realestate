#!/usr/bin/env python3
"""Pins the part of CF Meet's public Messaging contract that Real Estate calls.

    cf_meet_subset.py <cfmeet checkout>           rewrites the pinned file
    cf_meet_subset.py <cfmeet checkout> --check   fails when it is out of date

The checkout is only read. Continuous integration does not need it: the client
tests validate every request against the pinned file.
"""
import json
import pathlib
import subprocess
import sys

ROOT = pathlib.Path(__file__).resolve().parents[2]
OUT = ROOT / "contracts/external/cf-meet/messaging-v1.subset.json"
SOURCE = "packages/contracts/bundled/public/messaging/v1.openapi.json"
CALLS = {
    "createConversation": ("POST", "/v1/conversations"),
    "getConversation": ("GET", "/v1/conversations/{conversationId}"),
    "addMember": ("POST", "/v1/conversations/{conversationId}/members"),
    "removeMember": ("DELETE", "/v1/conversations/{conversationId}/members/{principalId}"),
}
TEXT = {"description", "summary", "title", "example", "examples"}


def main():
    checkout = pathlib.Path(sys.argv[1])
    api = json.loads((checkout / SOURCE).read_text())
    commit = subprocess.check_output(["git", "-C", str(checkout), "rev-parse", "HEAD"], text=True).strip()

    def plain(value, inside=False):
        """The value without references and without prose."""
        if isinstance(value, list):
            return [plain(v) for v in value]
        if not isinstance(value, dict):
            return value
        if "$ref" in value:
            target = api
            for part in value["$ref"][2:].split("/"):
                target = target[part]
            return plain(target)
        return {k: plain(v, k == "properties") for k, v in value.items() if inside or k not in TEXT}

    out = {}
    for name, (method, path) in CALLS.items():
        item = api["paths"][path]
        call = item[method.lower()]
        good = [s for s in call["responses"] if s.startswith("2")]
        answer = plain(call["responses"][good[-1]])["content"]["application/json"]["schema"]
        out[name] = {
            "method": method, "path": path,
            "parameters": [{k: p[k] for k in ("in", "name", "required", "schema") if k in p}
                           for p in plain(item.get("parameters", []) + call.get("parameters", []))],
            "responseRequired": answer.get("required", []),
            "security": [next(iter(s)) for s in call["security"]],
            "successStatus": good,
        }
        if "requestBody" in call:
            out[name]["requestBody"] = plain(call["requestBody"])["content"]["application/json"]["schema"]
    text = json.dumps({
        "note": "Pinned part of the CF Meet public Messaging contract that Real Estate calls. "
                "Written by scripts/contracts/cf_meet_subset.py; do not edit by hand.",
        "operations": out,
        "securitySchemes": {"customerCredential": plain(api["components"]["securitySchemes"]["customerCredential"])},
        "source": {"repository": "CosmicforgeHealthnet/cfmeet", "commit": commit, "file": SOURCE, "title": api["info"]["title"],
                   "version": api["info"]["version"], "server": api["servers"][0]["url"]},
    }, indent=2, sort_keys=True, ensure_ascii=False) + "\n"
    if "--check" in sys.argv:
        sys.exit(None if OUT.read_text() == text else f"{OUT.relative_to(ROOT)} is out of date")
    OUT.write_text(text)


if __name__ == "__main__":
    main()
