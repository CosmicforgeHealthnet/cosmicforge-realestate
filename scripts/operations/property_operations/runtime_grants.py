"""Render the Business runtime policy for review. Does not connect to a database."""
import argparse
import hashlib
from pathlib import Path
import re
import sys


SOURCE = Path(__file__).resolve().parents[2] / "database/business-operations-runtime-grants.sql"
PIN = "d89163d212069a1c78f6ad614910214cefd4c85237d405fb5112905760b5e4d8"
SCHEMAS = ("public", "po_owner", "po_business")


def validate(role):
    if (not re.fullmatch(r"[a-z][a-z0-9_]{0,62}", role) or role.startswith("pg_") or
            role in {"cf_business_runtime", "postgres", "public", "current_role", "current_user", "session_user", "none"}):
        raise ValueError("use a dedicated lowercase ASCII runtime login")


def guard(role):
    validate(role)
    return f"""
DO $$
DECLARE runtime_oid oid;
BEGIN
 SELECT oid INTO runtime_oid FROM pg_roles WHERE rolname='{role}' AND rolcanlogin
    AND NOT (rolsuper OR rolcreaterole OR rolcreatedb OR rolreplication OR rolbypassrls);
 IF current_database()<>'property_operations_db' OR runtime_oid IS NULL
 OR EXISTS (SELECT FROM pg_auth_members WHERE member=runtime_oid)
 OR EXISTS (SELECT FROM pg_database WHERE datname=current_database() AND datdba=runtime_oid)
 OR has_database_privilege(runtime_oid, current_database(), 'CREATE')
 OR EXISTS (SELECT FROM pg_namespace WHERE nspname IN ('public','po_owner','po_business','property_operations')
     AND (nspowner=runtime_oid OR has_schema_privilege(runtime_oid, oid, 'CREATE')))
 OR EXISTS (SELECT FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace
     WHERE n.nspname IN ('public','po_owner','po_business','property_operations') AND c.relowner=runtime_oid)
 THEN RAISE EXCEPTION 'Wrong database, missing login or privileged Property Operations runtime'; END IF;
END $$;
"""


def business(role):
    validate(role)
    source = SOURCE.read_text(encoding="utf-8")
    if hashlib.sha256(source.encode()).hexdigest() != PIN:
        raise ValueError("review the changed Business permissions before reusing them")
    source = source.removeprefix("\\set ON_ERROR_STOP on\n")
    source = source.replace("business_operations_db", "property_operations_db")
    source = source.replace("SCHEMA public", "SCHEMA po_business").replace("'public'", "'po_business'")
    # Check every historical denial, including inherited/table-column grants.
    denied = re.findall(r"^REVOKE ([A-Z,]+) ON ([a-z0-9_,]+) FROM \w+;", source, re.M)
    rows = ",\n".join(f" ('{names}','{rights}')" for rights, names in denied if rights != "ALL")
    source = source.replace("TO cf_business_runtime;", f'TO "{role}";')
    source = source.replace("FROM cf_business_runtime;", f'FROM "{role}";')
    source = source.replace("'cf_business_runtime'", f"'{role}'")
    return f"""GRANT USAGE ON SCHEMA po_business TO "{role}";
{source}
DO $$ BEGIN
 IF EXISTS (
  SELECT FROM (VALUES
{rows}
  ) AS policy(tables,permissions)
  CROSS JOIN LATERAL unnest(string_to_array(tables,',')) AS t(rel)
  CROSS JOIN LATERAL unnest(string_to_array(permissions,',')) AS p(perm)
  WHERE has_table_privilege('{role}', 'po_business.'||rel, perm)
     OR CASE WHEN perm IN ('INSERT','UPDATE')
        THEN has_any_column_privilege('{role}', 'po_business.'||rel, perm) ELSE false END
 ) THEN RAISE EXCEPTION 'Excessive Business runtime privileges'; END IF;
END $$;
""" + "".join(readiness(role, schema) for schema in SCHEMAS)


def readiness(role, schema):
    table = schema + ".goose_db_version"
    # Both readiness queries read max(version_id) WHERE is_applied. A table
    # SELECT or sequence grant is unnecessary even for the migration check.
    return f"""
REVOKE ALL ON TABLE {table} FROM "{role}";
REVOKE ALL ON SEQUENCE {table}_id_seq FROM "{role}";
GRANT SELECT(version_id, is_applied) ON {table} TO "{role}";
DO $$ BEGIN
 IF NOT has_schema_privilege('{role}','{schema}','USAGE')
 OR has_table_privilege('{role}','{table}','SELECT,INSERT,UPDATE,DELETE,TRUNCATE,REFERENCES,TRIGGER')
 OR (CASE WHEN current_setting('server_version_num')::integer >= 170000
          THEN has_table_privilege('{role}','{table}','MAINTAIN') ELSE false END)
 OR has_any_column_privilege('{role}','{table}','INSERT,UPDATE,REFERENCES')
 OR has_sequence_privilege('{role}','{table}_id_seq','USAGE,SELECT,UPDATE')
 OR EXISTS (SELECT FROM pg_attribute WHERE attrelid='{table}'::regclass
    AND attnum>0 AND NOT attisdropped AND has_column_privilege('{role}',attrelid,attnum,'SELECT')
      IS DISTINCT FROM (attname IN ('version_id','is_applied')))
 THEN RAISE EXCEPTION 'Excessive or missing migration readiness access'; END IF;
END $$;
"""


BEGIN = "BEGIN;\nSET LOCAL search_path = pg_catalog, po_business, pg_temp;\n"


def render(api, worker):
    if api == worker or {api, worker} & {"po_process", "candidate_writer"}:
        raise ValueError("separate dedicated API and worker logins are required")
    # Both preflights run before the first GRANT. No runtime login is created.
    return BEGIN + guard(api) + guard(worker) + business(api) + business(worker) + "COMMIT;\n"


def fixture_access(role):
    """Keep the original non-Business fixture grants inside the same transaction."""
    if role not in ("candidate_writer", "po_process"):
        raise ValueError("unapproved fixture login")
    return BEGIN + guard(role) + f"""
GRANT USAGE ON SCHEMA public,property_operations,po_owner TO {role};
GRANT SELECT,INSERT,UPDATE,DELETE ON ALL TABLES IN SCHEMA public,property_operations,po_owner TO {role};
GRANT USAGE,SELECT ON ALL SEQUENCES IN SCHEMA public,property_operations,po_owner TO {role};
""" + business(role) + "COMMIT;\n"


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--api-role", required=True)
    parser.add_argument("--worker-role", required=True)
    args = parser.parse_args()
    sys.stdout.buffer.write(render(args.api_role, args.worker_role).encode("utf-8"))
