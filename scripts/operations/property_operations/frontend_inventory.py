"""Inventory OpenAPI declarations without making any network requests."""

import argparse
import csv
import hashlib
import io
import json
from collections import Counter
from pathlib import Path

import yaml


ROOT = Path(__file__).resolve().parents[3]
DOCS = ROOT / "front-end/docs"
OUTPUT = DOCS / "property-operations/12-API-INTEGRATION-MATRIX.csv"
EVIDENCE = OUTPUT.with_name("api-reviewed.csv")
METHODS = {"get", "post", "put", "patch", "delete", "head", "options", "trace"}
FIELDS = (
    "contract method path operation_id security permission actor workspace journey "
    "disposition web_screen mobile_screen request_model response_model error_statuses "
    "integration_status web_test android_test ios_test gateway_evidence exclusion_reason "
    "operation_revision"
).split()


def json_value(value):
    return json.dumps(value, ensure_ascii=False, sort_keys=True, separators=(",", ":"))


def schema_summary(content):
    result = {}
    for mime, definition in content.items():
        schema = definition.get("schema", {})
        result[mime] = schema.get("$ref", schema.get("properties", schema))
    return json_value(result)


def inventory():
    reviewed = {}
    if EVIDENCE.exists():
        with EVIDENCE.open(encoding="utf-8", newline="") as stream:
            for row in csv.DictReader(stream):
                key = (row.pop("contract"), row.pop("method"), row.pop("path"))
                if key in reviewed:
                    raise SystemExit(f"Duplicate evidence row: {key}")
                reviewed[key] = {k: v for k, v in row.items() if v}
    rows = []
    for path in sorted((ROOT / "contracts/public/openapi").glob("*.yaml")):
        document = yaml.safe_load(path.read_text(encoding="utf-8"))
        # Including components makes changes to referenced local schemas visible.
        schema_revision = hashlib.sha256(json_value(document.get("components", {})).encode()).hexdigest()
        for route, item in sorted(document["paths"].items()):
            for method in sorted(METHODS & item.keys()):
                operation = item[method]
                statuses = {str(code): value for code, value in operation["responses"].items()}
                request = operation.get("requestBody", {})
                row = {
                    "contract": path.stem,
                    "method": method.upper(),
                    "path": route,
                    "operation_id": operation.get("operationId", ""),
                    "security": json_value(operation.get("security", document.get("security", []))),
                    "request_model": request.get("$ref") or schema_summary(request.get("content", {})),
                    "response_model": "; ".join(
                        str(res.get("$ref") or schema_summary(res.get("content", {})))
                        for code, res in statuses.items() if code.startswith("2")
                    ),
                    "error_statuses": " ".join(sorted(code for code in statuses if not code.startswith("2"))),
                    "disposition": "unclassified",
                    "integration_status": "unverified",
                    "operation_revision": hashlib.sha256(
                        json_value([schema_revision, item.get("parameters"), operation]).encode()
                    ).hexdigest(),
                }
                row.update(reviewed.pop((path.stem, method.upper(), route), {}))
                rows.append(row)
    if reviewed:
        raise SystemExit(f"Evidence refers to missing operations: {sorted(reviewed)}")
    return rows


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--check", action="store_true", help="fail if the tracked inventory differs")
    parser.add_argument("--acceptance", action="store_true", help="require every row to have a disposition")
    args = parser.parse_args()
    rows = inventory()
    buffer = io.StringIO(newline="")
    writer = csv.DictWriter(buffer, fieldnames=FIELDS, lineterminator="\n")
    writer.writeheader()
    writer.writerows(rows)
    generated = buffer.getvalue()
    if args.check:
        if not OUTPUT.exists() or OUTPUT.read_text(encoding="utf-8") != generated:
            raise SystemExit("OpenAPI changed. Rebuild and review the integration matrix.")
    else:
        OUTPUT.write_text(generated, encoding="utf-8", newline="\n")
    with (DOCS / "Ownesto-API-Coverage.csv").open(encoding="utf-8-sig", newline="") as stream:
        baseline = list(csv.DictReader(stream))
    baseline_contracts = {row["contract"] for row in baseline}
    pairs = lambda records: {(row["method"], row["path"]) for row in records}
    previous = pairs(baseline)
    current = pairs(row for row in rows if row["contract"] in baseline_contracts)
    print(f"{len(rows)} declarations, {len(pairs(rows))} distinct method/path pairs.")
    print(f"Original contract set: {len(current)} pairs, {len(current - previous)} added, {len(previous - current)} removed.")
    print(dict(Counter(row["disposition"] for row in rows)))
    if args.acceptance and any(row["disposition"] == "unclassified" for row in rows):
        raise SystemExit("API acceptance is incomplete. Review unclassified operations.")


if __name__ == "__main__":
    main()
