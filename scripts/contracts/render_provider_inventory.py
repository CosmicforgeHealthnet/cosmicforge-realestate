"""Rebuild the staging inventory from the checked-out sources, without a database."""
import argparse
import hashlib
import json
from pathlib import Path
import re
from collections import Counter

from legacy_source_paths import ORIGINS, checkout_path

ROOT = Path(__file__).resolve().parents[2]
DOC = ROOT / "docs/implementation"
PROVIDER = ROOT / "services/vendor-artisan-service"
USECASES = PROVIDER / "internal/usecases"


def read(path):
    return path.read_text(encoding="utf-8")


def catalogue_indexes():
    """Publish review indexes from the one embedded seed without copying the listings."""
    folder = PROVIDER / "catalogue"
    source = folder / "provider-taxonomy-1.1.0.json"
    digest = hashlib.sha256(source.read_bytes()).hexdigest()
    if digest != read(source.with_suffix(".sha256")).split()[0]:
        raise ValueError("Pinned catalogue checksum mismatch")
    seed = json.loads(read(source))
    manifest = {k: seed[k] for k in ("format", "version", "status", "counts")}
    manifest.update({"source": source.name, "sha256": digest, "indexes": {}})
    units = seed["unit_codes"]
    if not units or len(set(units)) != len(units) or any(not item.strip() for item in units):
        raise ValueError("Expected distinct unit codes")
    indexes = {"units/codes.json": units}
    templates = {}
    for role, level in (("VENDOR", "PRODUCT_TYPE"), ("ARTISAN", "SERVICE_TYPE")):
        nodes = [node for node in seed["nodes"] if node["role"] == role]
        departments = {}
        for node in nodes:
            if node["level"] == "DEPARTMENT":
                departments[node["key"]] = {k: node[k] for k in ("id", "key", "name")}
                departments[node["key"]]["counts"] = Counter()
        for node in nodes:
            if node["level"] == "DEPARTMENT":
                continue
            key = "/".join(node["key"].split("/")[:2])
            departments[key]["counts"][node["level"]] += 1
            if node["level"] == level:
                fields = node["attributes"]
                # Count the actual versions and field sets. A template name alone
                # is insufficient to identify category-specific overrides.
                schema = json.dumps(fields, sort_keys=True, separators=(",", ":")).encode()
                group = (role, node["attribute_template"], node["schema_version"], hashlib.sha256(schema).hexdigest())
                templates.setdefault(group, []).append(node["id"])
        if sum(d["counts"][level] for d in departments.values()) != seed["counts"][role + "_types"]:
            raise ValueError("Unaccounted canonical leaves for " + role)
        indexes[role.lower() + "/departments.json"] = list(departments.values())
    indexes["schemas/index.json"] = [
        {"role": role, "template": template, "version": version,
         "fields_sha256": checksum, "canonical_type_ids": ids}
        for (role, template, version, checksum), ids in sorted(templates.items())]
    for name, value in indexes.items():
        content = json.dumps(value, indent=2, ensure_ascii=False) + "\n"
        manifest["indexes"][name] = hashlib.sha256(content.encode()).hexdigest()
        yield folder / name, content
    yield folder / "seed-manifest.json", json.dumps(manifest, indent=2, ensure_ascii=False) + "\n"


def migrations():
    result = {}
    active = list((ROOT / "services").glob("*/migrations"))
    if any(p.parent.name in ORIGINS for p in active):
        raise ValueError("Archived migration chains cannot be active database owners")
    archived = [ROOT / "archive" / service / "migrations" for service in ORIGINS]
    for folder in sorted(active + archived, key=lambda p: p.parent.name):
        entries = []
        for source in sorted(folder.glob("[0-9]*.sql")):
            sql = read(source)
            up = sql.split("-- +goose Down")[0]
            version = int(source.name.split("_")[0])
            if version != len(entries) + 1:
                raise ValueError(f"Check migration sequence at {source.name}")
            entry = {"file": source.name, "sha256_lf": hashlib.sha256(sql.encode()).hexdigest()}
            if folder.parent == PROVIDER:
                entry["tables_introduced"] = re.findall(
                    r"(?im)^\s*CREATE\s+TABLE\s+(?:IF NOT EXISTS\s+)?([a-z0-9_]+)", up)
            entries.append(entry)
        if entries:
            result[folder.parent.name] = entries
    company = "property-operations-service"
    origins = ORIGINS
    rows = re.findall(r"^\| ([a-z-]+-service) \| ([a-z_]+_db) \|",
                      read(ROOT / "docs/architecture/DATABASE_OWNERSHIP.md"), re.M)
    owners = dict(rows)
    if (len(rows) != 10 or len(set(owners.values())) != 10 or
            owners.get(company) != "property_operations_db" or set(owners) & origins.keys() or
            set(result) != set(owners) | origins.keys()):
        raise ValueError("Check staging database ownership and retained migration chains")
    retained = {}
    for original, namespace in origins.items():
        path = ROOT / "services" / company / "origins" / namespace / "migrations"
        files = {f.name: hashlib.sha256(read(f).encode()).hexdigest() for f in path.glob("*.sql")}
        archived = {e["file"]: e["sha256_lf"] for e in result[original]}
        # The archived chain never changes. Later migrations continue its numbers.
        later = sorted(set(files) - set(archived))
        if (not files or {k: files[k] for k in files if k in archived} != archived or
                [int(f.split("_")[0]) for f in later] != list(range(len(archived) + 1, len(files) + 1))):
            raise ValueError(f"Retained migration drift in {namespace}")
        retained[original] = {"owner": company, "schema": "po_" + namespace,
                              "directory": path.relative_to(ROOT).as_posix(),
                              "later": [{"file": f, "sha256_lf": files[f]} for f in later]}
    return result, owners, retained


def operations(file):
    paths = json.loads(read(ROOT / "contracts" / file))["paths"]
    return sorted(f"{verb.upper()} {url}" for url, methods in paths.items()
                  for verb in methods if verb in ("get", "post", "put", "patch", "delete"))


def legacy_fingerprints(public, internal, events, scripts, reference):
    def fingerprint(obj):
        data = json.dumps(obj, sort_keys=True, separators=(",", ":"), ensure_ascii=False)
        return hashlib.sha256(data.encode("utf-8")).hexdigest()

    result = {}
    for kind, document in (("public", public), ("internal", internal)):
        result[kind] = {}
        for op in reference[kind]:
            method, path = op.split()
            operation = document["paths"][path][method.lower()].copy()
            if op == "POST /internal/v1/accounts/{id}/status":
                # The Admin-only enforcement rule is stricter. Preserve its
                # wire contract and separately review the changed authority.
                operation.pop("summary")
            result[kind][op] = fingerprint(operation)
        result[kind + "_components"] = fingerprint(document["components"])
    result["events"] = {name: fingerprint(event) for name, event in events.items()}
    result["migrations"] = {name: hashlib.sha256(sql.replace("\r\n", "\n").encode()).hexdigest()
                            for name, sql in scripts.items()}
    return result


def verify_legacy(matrix):
    baseline = json.loads(read(DOC / "vendor-artisan/legacy-contracts.json"))
    expected = baseline["sha256"]
    if matrix["baseline_sha"] != baseline["commit"] or [len(expected[k]) for k in ("public", "internal", "events", "migrations")] != [23, 3, 6, 4]:
        raise ValueError("Check legacy API, events and migrations against the audited commit")
    public = json.loads(read(ROOT / "contracts/public/openapi/artisan.yaml"))
    internal = json.loads(read(ROOT / "contracts/internal/openapi/artisan-service-domain.yaml"))
    events = {f: json.loads(read(ROOT / "contracts/events/artisans" / f)) for f in expected["events"]}
    scripts = {f: read(PROVIDER / "migrations" / f) for f in expected["migrations"]}
    current = legacy_fingerprints(public, internal, events, scripts, expected)
    # An operation the platform owner chose to replace is held to its reviewed
    # replacement; every other one must still equal the original.
    for op, change in baseline["superseded"].items():
        if op not in expected["public"] or current["public"][op] != change["sha256"]:
            raise ValueError(f"Review the replacement of {op}")
        current["public"][op] = expected["public"][op]
    if current != expected:
        raise ValueError("Legacy contract mismatch. Check the original operation, components, schema or SQL.")
    for op in expected["public"]:
        method, path = op.split()
        canonical = path.replace("/api/v1/artisan/", "/api/v1/vendor-artisan/", 1)

        def semantics(route):
            return {k: v for k, v in public["paths"][route][method.lower()].items() if k != "operationId"}

        if semantics(path) != semantics(canonical):
            raise ValueError(f"Compatibility alias mismatch for {op}")


def inventory():
    public = operations("public/openapi/artisan.yaml")
    canonical = [op for op in public if " /api/v1/vendor-artisan/" in op]
    legacy = [op.replace("/api/v1/artisan/", "/api/v1/vendor-artisan/", 1)
              for op in public if " /api/v1/artisan/" in op]
    if canonical != legacy or len(public) != 2 * len(canonical) or not canonical:
        raise ValueError("Provider gateway aliases have diverged")
    internal = operations("internal/openapi/artisan-service-domain.yaml")
    events = sorted(p.name.removesuffix(".schema.json")
                    for p in (ROOT / "contracts/events/artisans").glob("*.schema.json"))
    sources = "\n".join(read(p) for p in sorted(USECASES.glob("*.go")) if not p.name.endswith("_test.go"))
    worker = sources.split("func (s *svc) sweepProvider(", 1)[1].split("\n}", 1)[0]
    steps = re.findall(r'\{"(\w+)", s\.(\w+)\}', worker)
    sweep = sorted({method for _, method in steps})
    references = [name for name in re.findall(r"\bs\.(\w+)", worker) if name not in ("mail", "runSweepSteps")]
    if len(steps) != len(sweep) or any(label != method for label, method in steps) or sorted(references) != sweep:
        raise ValueError("Check sweep registrations against the observed worker names")
    durable = sorted(set(re.findall(r'\b\w*Consumer\s*=\s*"(artisan-service-[\w-]+)"', sources)))
    broker = read(ROOT / "infrastructure/docker/staging/broker.conf")
    finance = re.findall(r'"(finance\.[\w.]+\.v1)":\s*"(artisan-service-[\w-]+)"', sources)
    expected = {f"$JS.API.CONSUMER.CREATE.REALESTATE_FINANCE.{name}.realestate.{subject}"
                for subject, name in finance}
    granted = set(re.findall(r'"(\$JS\.API\.CONSUMER\.CREATE\.REALESTATE_FINANCE\.artisan-service-[^"]+)"', broker))
    if not finance or expected != granted or len(set(name for _, name in finance)) != len(finance):
        raise ValueError("Check exact finance filters for the Provider worker")
    for subject, _ in finance:
        if not (ROOT / "contracts/events/payments" / (subject + ".schema.json")).is_file():
            raise ValueError(f"Missing Payment contract {subject}")
    durable = sorted(durable + [name for _, name in finance])
    for name in durable:
        if f".{name}\"" not in broker:
            raise ValueError(f"Check staging consumer {name}")
    customer = ROOT / "services/marketplace-service/internal/customer"
    for filename, constant in [("appointment_alerts.go", "AppointmentConsumer"), ("commitments.go", "CommerceConsumer")]:
        consumer = re.search(rf'\b{constant}\s*=\s*"([^"]+)"', read(customer / filename))
        if not consumer or f"REALESTATE_ARTISAN.{consumer[1]}\"" not in broker:
            raise ValueError(f"Missing Marketplace durable for {constant}")
    if not sweep or not durable:
        raise ValueError("Missing worker inventory")
    schema, owners, retained = migrations()
    matrix = json.loads(read(DOC / "vendor-artisan-requirements-matrix.json"))
    verify_legacy(matrix)
    counts = {}
    for key, size in (("requirements", 428), ("journeys", 43)):
        rows = matrix[key]
        if len(rows) != size or len({r["id"] for r in rows}) != size:
            raise ValueError(f"Unexpected {key} matrix")
        counts[key] = dict(sorted(Counter(r["status"] for r in rows).items()))
    for row in matrix["requirements"]:
        for source in row["code_path"].split(";"):
            if not (ROOT / checkout_path(source.strip())).exists():
                raise ValueError(f"Missing implementation path for {row['id']}")
    for row in matrix["journeys"]:
        if set(row["test_sources"]) != set(row["test_name"].split(", ")):
            raise ValueError(f"Missing journey mappings for {row['id']}")
        for name, source in row["test_sources"].items():
            if not source.endswith("_test.go") or f"func {name}(" not in read(ROOT / checkout_path(source)):
                raise ValueError(f"Review {row['id']} test {name}")
    return {
        "scope": "Staging source inventory. Counts describe registered interfaces and schema history, not certification.",
        "counts": {**counts, "public_per_prefix": len(canonical), "internal": len(internal),
                   "event_schemas": len(events), "durables": len(durable), "sweep_calls": len(sweep),
                   "migration_heads": {k: len(v) for k, v in schema.items()}},
        "legacy_prefix": "/api/v1/artisan", "public_operations": canonical, "internal_operations": internal,
        "event_schemas": events, "durable_consumers": durable, "sweep_calls": sweep,
        "database_owners": owners, "retained_chains": retained,
        "migration_directory": "services/{service}/migrations", "migrations": schema,
    }


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--check", action="store_true")
    args = parser.parse_args()
    output = DOC / "vendor-artisan-inventory.json"
    data = inventory()
    body = json.dumps(data, indent=2, ensure_ascii=False) + "\n"
    if args.check:
        if not output.is_file() or read(output) != body:
            raise SystemExit("Run python scripts/contracts/render_provider_inventory.py and review the diff")
    else:
        output.write_text(body, encoding="utf-8", newline="\n")
    for path, content in catalogue_indexes():
        if args.check:
            if not path.is_file() or path.read_bytes() != content.encode():
                raise SystemExit(f"Regenerate catalogue index {path.name}")
        else:
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_bytes(content.encode())
    print(json.dumps(data["counts"]))
