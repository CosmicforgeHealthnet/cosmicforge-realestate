#!/usr/bin/env python3
"""Reads the migrated schema at two versions and writes database-catalogue.json.

    catalogue.py <server-url>

It creates two empty databases, migrates one to the original head (9) and one
to the current head, reads the catalogue and drops both databases again.
"""
import json
import os
import pathlib
import subprocess
import sys
import urllib.parse
import uuid

ROOT = pathlib.Path(__file__).resolve().parents[2]
SERVICE = ROOT / "services/professional-services-service"
OUT = ROOT / "docs/implementation/professional-services/database-catalogue.json"
QUERY = """
SELECT json_object_agg(t.name, t.body ORDER BY t.name) FROM (
 SELECT c.relname AS name, json_build_object(
  'columns', (SELECT json_agg(json_build_object('name',a.attname,'type',format_type(a.atttypid,a.atttypmod),'required',a.attnotnull,'default',pg_get_expr(d.adbin,d.adrelid)) ORDER BY a.attnum)
     FROM pg_attribute a LEFT JOIN pg_attrdef d ON d.adrelid=a.attrelid AND d.adnum=a.attnum WHERE a.attrelid=c.oid AND a.attnum>0 AND NOT a.attisdropped),
  'rules', (SELECT coalesce(json_agg(pg_get_constraintdef(k.oid) ORDER BY k.contype,k.conname),'[]') FROM pg_constraint k WHERE k.conrelid=c.oid AND k.contype IN ('p','u','f','c','x')),
  'unique', (SELECT coalesce(json_agg(pg_get_indexdef(i.indexrelid) ORDER BY i.indexrelid::regclass::text),'[]') FROM pg_index i WHERE i.indrelid=c.oid AND i.indisunique AND NOT i.indisprimary),
  'indexes', (SELECT count(*) FROM pg_index i WHERE i.indrelid=c.oid),
  'triggers', (SELECT coalesce(json_agg(g.tgname ORDER BY g.tgname),'[]') FROM pg_trigger g WHERE g.tgrelid=c.oid AND NOT g.tgisinternal)) AS body
 FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND c.relkind IN ('r','p') AND c.relname<>'goose_db_version') t
"""


def sql(url, text):
    return subprocess.run(["psql", url, "-XAtqc", text], check=True, capture_output=True, text=True).stdout.strip()


def at(server, version):
    name = "catalogue_" + uuid.uuid4().hex[:12]
    parts = urllib.parse.urlsplit(server)
    url = urllib.parse.urlunsplit(parts._replace(path="/" + name))
    sql(server, f"CREATE DATABASE {name}")
    try:
        run = lambda *args: subprocess.run(["go", "run", "./cmd/migrate", *args], cwd=SERVICE, env={**os.environ, "DATABASE_URL": url}, check=True, capture_output=True)
        run("up")
        if version:
            run("down-to", str(version))
        return json.loads(sql(url, QUERY))
    finally:
        sql(server, f"DROP DATABASE {name} WITH (FORCE)")


def main():
    if len(sys.argv) != 2:
        sys.exit(__doc__)
    before, now = at(sys.argv[1], 9), at(sys.argv[1], 0)
    OUT.write_text(json.dumps({"original_head": 9, "original": before, "current": now}, indent=1) + "\n")
    print(len(before), "tables became", len(now))


if __name__ == "__main__":
    main()
