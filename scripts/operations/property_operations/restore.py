"""Restore frozen legacy schemas into independent namespaces and verify exact row preservation."""
import json
import re

from catalogue import HERE, digest, inspect, validate_history
from snapshot import batches, capture, measure, validate

TARGET = "property_operations_db"


def backup(db, source, copy):
    """Only restore an archive this invocation built from an isolated local database."""
    path = db.base / (source + ".dump")
    db.run("pg_dump", "--format=custom", "--no-owner", "--no-acl", "--file", path, "--dbname", source,
           variables={"PGOPTIONS": db.env["PGOPTIONS"] + " -c default_transaction_read_only=on"})
    db.create(copy)
    db.run("pg_restore", "--single-transaction", "--no-owner", "--no-acl", "--no-tablespaces",
           "--dbname", copy, path)


def verify(db, database, schema, origin, spec, meta, label):
    validate_history(db, database, schema, len(spec["migrations"]))
    if inspect(db, database, schema) != spec["objects"]:
        raise ValueError(f"{label}.{schema}: database definition drift")
    observed = capture(db, database, schema, origin, spec["objects"], db.base / label / schema)
    if observed != meta:
        names = [name for name, report in meta["tables"].items() if observed["tables"].get(name) != report]
        raise ValueError(f"{label}.{schema}: content, sequence or aggregate drift ({len(names)} tables)")


def prepare(db, origin, spec, source):
    """Generate both schema sections locally even for independently supplied COPY bundles."""
    schema = spec["schema"]
    scratch = "restore_" + schema
    backup(db, spec["database"], scratch)
    verify(db, scratch, "public", origin, spec, source, scratch)
    # This database is the private restore test. The donor remains untouched.
    db.sql(scratch, f'ALTER SCHEMA public RENAME TO "{schema}";')
    return [db.run("pg_dump", "--schema-only", "--no-owner", "--no-privileges", "--no-tablespaces",
                   "--section=" + section, "--dbname", scratch).decode("utf-8")
            for section in ("pre-data", "post-data")]


def batch_id(items):
    return digest([(name, measure(file)) for name, file, _ in items])


def load(db, origin, spec, meta, sections, inject=False):
    """A phase can advance only on the same origin, schema, scripts, sequence values and content."""
    folder = db.base / "input" / origin
    validate(meta, spec["objects"], folder)
    schema = spec["schema"]
    pin = digest([origin, spec, meta])
    state = db.sql(TARGET, f"SELECT manifest||':'||phase FROM po_import.source WHERE origin='{origin}';")
    if not state:
        db.sql(TARGET, f"""BEGIN;
{sections[0]}
REVOKE ALL ON SCHEMA "{schema}" FROM PUBLIC;
INSERT INTO po_import.source(origin,manifest,phase) VALUES ('{origin}','{pin}','LOADING');
COMMIT;""")
    elif state not in (pin + ":LOADING", pin + ":SEALED"):
        raise ValueError("refusing to resume a different snapshot")
    existing = db.sql(TARGET, f"""SELECT json_build_array(batch,content,row_count) FROM po_import.batches
                                WHERE origin='{origin}' ORDER BY batch;""")
    receipts = {i: (h, n) for i, h, n in map(json.loads, existing.splitlines())}
    changed = 0
    for i, items in enumerate(batches(folder, meta, db.base / "split" / origin)):
        checksum = batch_id(items)
        rows = sum(count for _, _, count in items)
        if i in receipts:
            if receipts.pop(i) != (checksum, rows):
                raise ValueError(f"{origin}: batch {i} receipt mismatch")
            continue
        if state.endswith(":SEALED"):
            raise ValueError("missing receipt after seal")
        sql = ["BEGIN;"]
        for name, path, count in items:
            if count:
                relative = path.relative_to(db.base).as_posix()
                sql.append(f"""\\copy "{schema}"."{name}" FROM '{relative}'""")
        if inject and i > 0 and rows > 0:
            # Exercise loss of a partially copied batch before the receipt commits.
            sql.append("SELECT 1 / 0;")
        sql.append(f"""INSERT INTO po_import.batches VALUES ('{origin}',{i},'{checksum}',{rows});
                      UPDATE po_import.failures SET resolved=true WHERE origin='{origin}' AND batch={i};
                      COMMIT;""")
        try:
            db.sql(TARGET, "\n".join(sql), cwd=db.base)
        except RuntimeError as err:
            code = re.search(r"\(([0-9A-Z]{5})\b", str(err))
            reason = code[1] if code else "TOOL_ERROR"
            db.sql(TARGET, f"INSERT INTO po_import.failures VALUES ('{origin}',{i},'{reason}',false);")
            raise
        changed += 1
    if receipts:
        raise ValueError("unknown batch receipts")
    if not state.endswith(":SEALED"):
        sql = ["BEGIN;"]
        # No consumers can read the namespace until the rehearsal ends. setval is
        # non-transactional, so a failed seal repeats the exact frozen values.
        for name, (value, called) in meta["sequences"].items():
            sql.append(f"""SELECT pg_catalog.setval('"{schema}"."{name}"',{value},{str(called).lower()});""")
        sql.append(sections[1])
        sql.append(f"UPDATE po_import.source SET phase='SEALED' WHERE origin='{origin}'; COMMIT;")
        db.sql(TARGET, "\n".join(sql))
    return changed
