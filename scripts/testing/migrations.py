"""Retest the migrations of every service on PostgreSQL 16.

python3 scripts/testing/migrations.py <old> <new> <postgres-url> [dumps] > report.json

<old> and <new> are directories with the migrate commands of the revision that
is deployed and of this one (<service>-migrate). <dumps> holds custom-format
pg_dump files of the databases that the old revision filled, named like the
databases. Every database made here is called mig_* and dropped again; no
other database is touched. Property Operations accepts only its real database name,
so each of its databases gets a PostgreSQL cluster of its own.

For every service: an empty database comes to the same schema as an upgraded
one; an upgrade keeps every row; an upgrade that is killed halfway continues;
a second run changes nothing; a backup restores to the same rows; going back
to the old version and forward again keeps every row that the old one knew.
"""
import hashlib
import importlib.util
import json
import pathlib
import os
import random
import re
import subprocess
import sys
import time
from urllib.parse import urlsplit, urlunsplit

OLD, NEW, URL = pathlib.Path(sys.argv[1]), pathlib.Path(sys.argv[2]), sys.argv[3]
DUMPS = pathlib.Path(sys.argv[4]) if len(sys.argv) > 4 else None
SERVICES = os.environ["CF_ONLY"].split() if os.environ.get("CF_ONLY") else ["admin", "artisan", "marketplace", "media-document", "notification", "payment", "professional-services",
            "property-manager", "property-operations", "verification"]


CLUSTERS = {}


def cluster():
    spec = importlib.util.spec_from_file_location("shards", pathlib.Path(__file__).with_name("e2e-shards.py"))
    shards = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(shards)
    return shards.Cluster()


def url(name):
    if name in CLUSTERS:
        return CLUSTERS[name].url.replace("/postgres?", "/property_operations_db?")
    p = urlsplit(URL)
    return urlunsplit((p.scheme, p.netloc, "/" + name, p.query, ""))


def run(*cmd, ok=True, **kw):
    r = subprocess.run([str(c) for c in cmd], capture_output=True, text=True, **kw)
    if ok and r.returncode:
        raise SystemExit(f"{' '.join(map(str, cmd[:2]))} failed: {r.stderr[-800:]}")
    return r


def sql(name, text):
    return run("psql", url(name), "-v", "ON_ERROR_STOP=1", "-AtXc", text).stdout.strip()


def fresh(name):
    assert name.startswith("mig_")
    if name.startswith("mig_property_operations"):
        CLUSTERS[name] = c = cluster()
        run("psql", c.url, "-c", "CREATE DATABASE property_operations_db")
        return name
    sql("postgres", f"DROP DATABASE IF EXISTS {name} WITH (FORCE)")
    sql("postgres", f"CREATE DATABASE {name}")
    return name


def drop(*names):
    for name in names:
        assert name.startswith("mig_")
        if name in CLUSTERS:
            CLUSTERS.pop(name).close()
            continue
        sql("postgres", f"DROP DATABASE IF EXISTS {name} WITH (FORCE)")


def migrate(where, service, name, *args, ok=True):
    return run(where / f"{service}-service-migrate", *(args or ["up"]), ok=ok, env={**os.environ, "DATABASE_URL": url(name)})


def schema(name):
    """The schema without what differs between two dumps of the same one."""
    text = run("pg_dump", url(name), "-s", "--no-owner").stdout
    lines = [x for x in text.splitlines() if x and not x.startswith(("--", "\\restrict", "\\unrestrict"))]
    # Columns of a table stand in the order in which they were added, and a
    # restored expression has fewer redundant parentheses than a created one.
    return sorted(" ".join(re.sub(r"[()]", " ", x).rstrip(", ").split()) for x in lines)


def rows(name, like=None):
    """Count and digest of every table; with like, over the columns it has."""
    out = {}
    listed = sql(name, "SELECT table_schema||'.'||table_name||'|'||string_agg(quote_ident(column_name),',' ORDER BY column_name) FROM information_schema.columns JOIN information_schema.tables USING(table_schema,table_name) WHERE table_type='BASE TABLE' AND table_schema NOT IN ('pg_catalog','information_schema') AND is_generated='NEVER' GROUP BY table_schema,table_name")
    for line in filter(None, listed.splitlines()):
        table, columns = line.split("|")
        if "goose" in table:
            continue
        if like is not None:
            if table not in like:
                continue
            columns = like[table][0]
        quoted = ".".join(f'"{x}"' for x in table.split(".", 1))
        n, digest = sql(name, f"SELECT count(*),coalesce(md5(string_agg(h,'' ORDER BY h)),'') FROM (SELECT md5(ROW({columns})::text) h FROM {quoted}) x").split("|")
        out[table] = (columns, int(n), digest)
    return out


def compare(before, after):
    """Tables whose rows changed, or that are gone."""
    return sorted(t for t, v in before.items() if t not in after or after[t][1:] != v[1:])


def faults(name):
    return {
        "invalid_indexes": int(sql(name, "SELECT count(*) FROM pg_index WHERE NOT indisvalid OR NOT indisready")),
        "unvalidated_constraints": int(sql(name, "SELECT count(*) FROM pg_constraint WHERE NOT convalidated")),
        "foreign_keys": int(sql(name, "SELECT count(*) FROM pg_constraint WHERE contype='f'")),
        "foreign_keys_without_index": sql(name, """SELECT coalesce(string_agg(conrelid::regclass||'.'||conname,' ' ORDER BY 1),'') FROM pg_constraint c WHERE contype='f' AND NOT EXISTS(
 SELECT FROM pg_index i WHERE i.indrelid=c.conrelid AND i.indpred IS NULL AND (i.indkey::smallint[])[0:cardinality(c.conkey)-1] @> c.conkey)""").split(),
        "indexes": int(sql(name, "SELECT count(*) FROM pg_indexes WHERE schemaname NOT IN ('pg_catalog','information_schema')")),
    }


def check(service):
    tag = "mig_" + service.replace("-", "_")
    clean, old, cut = fresh(tag + "_new"), fresh(tag + "_up"), fresh(tag + "_cut")
    began = time.monotonic()
    migrate(NEW, service, clean)
    out = {"service": service, "fresh_seconds": round(time.monotonic() - began, 1)}
    want = schema(clean)
    out.update(faults(clean))

    dump = DUMPS and next((d for d in DUMPS.glob("*.dump") if re.sub(r"_db$", "", d.stem).replace("_", "-") == service), None)
    for name in (old, cut):
        if dump:
            run("pg_restore", "-d", url(name), "--no-owner", dump)
        else:
            migrate(OLD, service, name)
    was = migrate(OLD, service, old, "version").stdout.strip()
    before, before_cut = rows(old), rows(cut)
    out["filled_by"] = dump.name if dump else "migrations only"
    out["rows_before"] = sum(v[1] for v in before.values())
    began = time.monotonic()
    migrate(NEW, service, old)
    out["upgrade_seconds"] = round(time.monotonic() - began, 1)
    out["version"] = f"{was} to {migrate(NEW, service, old, 'version').stdout.strip()}".replace("\n", ",")
    out["changed_by_upgrade"] = compare(before, rows(old, before))
    out["same_schema"] = schema(old) == want
    after = rows(old)
    migrate(NEW, service, old)
    out["second_run_changes"] = compare(after, rows(old))

    # Killed again and again, from an empty database: it must come to the same end.
    broken, tries = fresh(tag + "_kill"), 0
    while tries < 6:
        p = subprocess.Popen([NEW / f"{service}-service-migrate", "up"], env={**os.environ, "DATABASE_URL": url(broken)}, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        time.sleep(random.uniform(0.05, max(0.2, out["fresh_seconds"] / 3)))
        p.kill()
        p.wait()
        tries += 1
    migrate(NEW, service, broken)
    out["same_schema_after_kills"] = schema(broken) == want
    p = subprocess.Popen([NEW / f"{service}-service-migrate", "up"], env={**os.environ, "DATABASE_URL": url(cut)}, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    time.sleep(0.05)
    p.kill()
    p.wait()
    migrate(NEW, service, cut)
    out["changed_by_killed_upgrade"] = compare(before_cut, rows(cut, before_cut))

    file = pathlib.Path("/tmp") / f"{tag}.backup"
    back = fresh(tag + "_back")
    run("pg_dump", url(old), "-Fc", "-f", file)
    run("pg_restore", "-d", url(back), "--no-owner", "--exit-on-error", file)
    out["backup_sha256"] = hashlib.sha256(file.read_bytes()).hexdigest()
    file.unlink()
    out["changed_by_restore"] = compare(after, rows(back))
    out["same_schema_after_restore"] = schema(back) == want

    if "," not in was and "\n" not in was and was.isdigit():
        r = migrate(NEW, service, back, "down-to", was, ok=False)
        if r.returncode:
            out["back_and_forward"] = "no way back: " + r.stderr.strip()[-200:]
        else:
            migrate(NEW, service, back)
            out["back_and_forward"] = compare(before, rows(back, before)) or "kept every row"
    drop(clean, old, cut, broken, back)
    bad = out["changed_by_upgrade"] + out["changed_by_killed_upgrade"] + out["second_run_changes"] + out["changed_by_restore"]
    out["passed"] = not bad and out["same_schema"] and out["same_schema_after_kills"] and out["same_schema_after_restore"] and not out["invalid_indexes"] and not out["unvalidated_constraints"]
    return out


if __name__ == "__main__":
    results = []
    try:
        for s in SERVICES:
            results.append(check(s))
            print(s, "passed" if results[-1]["passed"] else "FAILED", file=sys.stderr, flush=True)
    finally:
        for c in CLUSTERS.values():
            c.close()
        json.dump(results, sys.stdout, indent=1)
    sys.exit(0 if all(r["passed"] for r in results) else 1)
