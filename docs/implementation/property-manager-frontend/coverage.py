"""Run from the repository root. Reject unclassified or removed operations."""
import csv
import json
from pathlib import Path

here = Path(__file__).parent
records = list(csv.DictReader((here / "routes.csv").open()))
for audience, spec in [("P", "public/openapi/property-manager"), ("I", "internal/openapi/property-manager-service-domain")]:
    paths = json.loads(Path("contracts/" + spec + ".yaml").read_text(encoding="utf-8"))["paths"]
    index = {(path, m.upper()): op for path, methods in paths.items() for m, op in methods.items()}
    for row in records:
        ref, method, route, op_id, area, consumer = list(row.values())[:6]
        if ref[0] != audience:
            continue
        op = index.pop((route, method))
        assert op["operationId"] == op_id
        internal = audience == "I"
        params = op.get("parameters", [])
        status = next(s for s in op["responses"] if s.startswith("2"))
        ptr = spec + ".yaml#/paths/" + route.replace("/", "~1") + "/" + method.lower()
        state = "excluded: signed service" if internal else "open"
        row.update(service="property-manager-service",
                   authentication="service JWT" if internal else "PM bearer" if op["security"] else "public/challenge",
                   permission=op.get("description", "public"), workflow=op["summary"],
                   request=ptr + "/requestBody" if "requestBody" in op else "no body",
                   parameters=" ".join(p["name"] + ("*" if p["required"] else "") for p in params),
                   response=ptr + "/responses/" + status,
                   errors=" ".join(k for k in op["responses"] if not k.startswith("2")) or "undocumented",
                   keyed=any(p["name"] == "Idempotency-Key" for p in params),
                   web=state, android=state, ios=state, automated="unverified", e2e="unverified",
                   dependency="service caller" if internal else "handler contract, UI and gateway proof")
    assert not index, list(index)

for name, selected in {"API_COVERAGE_MATRIX": records,
                       "BACKEND_ONLY": [r for r in records if r["consumer"] == "server only"],
                       "SHARED_INFRASTRUCTURE": [r for r in records if r["consumer"] == "lifecycle"]}.items():
    with (here / (name + ".csv")).open("w", newline="", encoding="utf-8") as f:
        writer = csv.DictWriter(f, fieldnames=records[0].keys(), lineterminator="\n")
        writer.writeheader()
        writer.writerows(selected)
