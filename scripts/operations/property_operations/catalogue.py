"""Versioned logical migration map generated from the actual Goose chains."""
import hashlib
import json
from pathlib import Path

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[2]
# Historical sources retain their module identities and exact migration bytes.
ARCHIVE = ROOT / "archive"
DOCS = ROOT / "docs" / "implementation" / "property-operations-consolidation"
ORIGINS = {
    "OWNER": ("individual_owner_db", "individual-owner-service", "po_owner"),
    "BUSINESS": ("business_operations_db", "business-operations-service", "po_business"),
}
FORMAT = 1


def dumps(value):
    return json.dumps(value, ensure_ascii=False, sort_keys=True, separators=(",", ":"), allow_nan=False)


def digest(value):
    return hashlib.sha256(dumps(value).encode("utf-8")).hexdigest()


def file_hash(path):
    # A Git CRLF worktree and its Linux checkout describe the same SQL.
    return hashlib.sha256(path.read_text(encoding="utf-8").encode("utf-8")).hexdigest()


def chain(service):
    base = ARCHIVE / service
    versions = []
    for path in sorted((base / "migrations").glob("*.sql")):
        version = int(path.name.split("_")[0])
        if version != len(versions) + 1:
            raise ValueError(f"{service}: unexpected migration sequence at {path.name}")
        versions.append({"version": version, "file": path.name, "sha256": file_hash(path)})
    sqlc = {p.relative_to(base).as_posix(): file_hash(p)
            for pattern in ("sql/sqlc.yaml", "sql/queries/*.sql", "internal/repositories/db/*.go")
            for p in sorted(base.glob(pattern))}
    if not versions or not sqlc:
        raise ValueError(f"incomplete source tree for {service}")
    return {"migrations": versions, "sqlc": sqlc}


def current(namespace):
    """How many migrations the consolidated service now runs in a schema."""
    folder = ROOT / "services/property-operations-service/origins" / namespace.removeprefix("po_") / "migrations"
    versions = sorted(int(p.name.split("_")[0]) for p in folder.glob("*.sql"))
    if not versions or versions != list(range(1, len(versions) + 1)):
        raise ValueError(f"unexpected migration sequence in {folder}")
    return len(versions)


def inspect(db, database, schema):
    raw = db.sql(database, f'SET search_path TO "{schema}";\n' +
                 (HERE / "catalogue.sql").read_text(encoding="utf-8"))
    data = {"relation": {}, "type": {}, "function": {}, "extension": {}}
    for line in raw.split("\n"):
        # pg_get_* qualifies only some names. Canonicalize the origin prefix,
        # retaining any references to *other* schemas for drift detection.
        kind, name, obj = json.loads(line.replace(schema + ".", "@local."))
        if name in data[kind]:
            raise ValueError(f"duplicate object {schema}.{name}")
        data[kind][name] = obj
    return data


def tables(objects):
    return {k: v for k, v in objects["relation"].items() if v["kind"] == "r"}


def validate_history(db, database, schema, version):
    value = db.sql(database, f"""
    WITH latest AS (
      SELECT DISTINCT ON (version_id) version_id,is_applied
      FROM "{schema}".goose_db_version ORDER BY version_id,id DESC)
    SELECT json_agg(version_id ORDER BY version_id) FROM latest WHERE is_applied AND version_id>0;""")
    if json.loads(value) != list(range(1, version + 1)):
        raise ValueError(f"{database}.{schema}: missing, extra or unapplied Goose versions")


def baseline(db):
    result = {"format": FORMAT, "postgres_major": 18, "origins": {}}
    for origin, (database, service, namespace) in ORIGINS.items():
        spec = chain(service)
        db.migrate(database, ARCHIVE / service)
        validate_history(db, database, "public", len(spec["migrations"]))
        objects = inspect(db, database, "public")
        spec.update(service=service, database=database, schema=namespace,
                    objects=objects, schema_sha256=digest(objects))
        result["origins"][origin] = spec
    by_origin = [set(tables(s["objects"])) for s in result["origins"].values()]
    result["shared_table_names"] = sorted(set.intersection(*by_origin))
    return result


def encode_catalogue(catalogue):
    # One JSON object per line keeps the review diff bounded for large schemas.
    rows = [{"format": FORMAT, "postgres_major": catalogue["postgres_major"],
             "shared_table_names": catalogue["shared_table_names"]}]
    for origin, spec in catalogue["origins"].items():
        rows.append({"origin": origin, **{k: spec[k] for k in ("service", "database", "schema", "schema_sha256")}})
        for migration in spec["migrations"]:
            rows.append({"origin": origin, "migration": migration})
        for name, checksum in spec["sqlc"].items():
            rows.append({"origin": origin, "sqlc": name, "sha256": checksum})
        for kind, members in spec["objects"].items():
            for name, detail in sorted(members.items()):
                rows.append({"origin": origin, "kind": kind, "name": name,
                             "target": f"{spec['schema']}.{name}", "detail": detail})
    return "".join(dumps(row) + "\n" for row in rows)


def write_catalogue(catalogue, check=False):
    target = DOCS / "source-database-catalogue.v1.jsonl"
    content = encode_catalogue(catalogue)
    if check:
        if not target.is_file() or target.read_text(encoding="utf-8") != content:
            raise ValueError("reviewed database catalogue is stale")
    else:
        target.parent.mkdir(exist_ok=True, parents=True)
        target.write_text(content, encoding="utf-8", newline="\n")
    for origin, spec in catalogue["origins"].items():
        print(origin, "Goose", len(spec["migrations"]), "tables", len(tables(spec["objects"])),
              "schema", spec["schema_sha256"])
    print("shared table names", len(catalogue["shared_table_names"]))
