"""Verify the candidate runtime ACLs on a disposable loopback PostgreSQL 18 instance."""
import argparse
import secrets

from fixtures import seeded_database
from runtime_grants import SCHEMAS, fixture_access, render
from sandbox import isolated


def expect_error(run, sql, sqlstate):
    try:
        run(sql)
    except RuntimeError as err:
        if f"({sqlstate} " in str(err):
            return
        raise
    raise AssertionError(f"expected SQLSTATE {sqlstate}")


def verify(db, database, role, password):
    def runtime(statement):
        result = db.run("psql", "-XqAt", "-v", "ON_ERROR_STOP=1", "-v", "VERBOSITY=verbose",
                        "-d", database, "-f", "-", data=statement.encode(),
                        variables={"PGUSER": role, "PGPASSWORD": password})
        return result.decode("utf-8").strip()

    for schema in SCHEMAS:
        if int(runtime(f"SET search_path={schema}; SELECT coalesce(max(version_id),0) "
                       "FROM goose_db_version WHERE is_applied;")) <= 0:
            raise AssertionError("runtime cannot check schema readiness")
        expect_error(runtime, f"SELECT * FROM {schema}.goose_db_version;", "42501")
        expect_error(runtime, f"UPDATE {schema}.goose_db_version SET is_applied=false;", "42501")
        expect_error(runtime, f"SELECT nextval('{schema}.goose_db_version_id_seq');", "42501")

    # Exercise row locks, append-only audit, session and worker writes as the
    # login itself. Use a rollback to keep the second role's data independent.
    result = runtime("""
    BEGIN;
    SET LOCAL search_path=po_business;
    INSERT INTO business_accounts(id,email,display_name)
      VALUES ('01900000-0000-7000-8000-000000000001','example@example.invalid','Example');
    INSERT INTO organisations(id,representative_account_id,name)
      SELECT '01900000-0000-7000-8000-000000000002',id,'Example company' FROM business_accounts;
    INSERT INTO business_sessions(id,account_id,organisation_id,created_at,expires_at,last_refreshed_at)
      SELECT '01900000-0000-7000-8000-000000000003',representative_account_id,id,now(),now()+interval '1 hour',now()
      FROM organisations;
    UPDATE business_sessions SET revoked_at=now(),revoke_reason='logout' WHERE revoked_at IS NULL;
    INSERT INTO audit_events(id,actor_id,organisation_id,action,target_type,target_id)
      SELECT '01900000-0000-7000-8000-000000000004',account_id,organisation_id,'logout','session',id
      FROM business_sessions WHERE revoked_at IS NOT NULL;
    INSERT INTO outbox_events(event_id,event_type,producer,aggregate_type,aggregate_id,subject,payload,occurred_at)
      SELECT id,'example.v1','business-operations-service',target_type,target_id,'local.example.v1','{}',now()
      FROM audit_events;
    WITH due AS (SELECT event_id FROM outbox_events WHERE published_at IS NULL
      AND next_attempt_at <= now() FOR UPDATE SKIP LOCKED)
    UPDATE outbox_events SET attempts=attempts+1,lease_owner='local',lease_expires_at=now()+interval '1 minute'
      WHERE event_id IN (SELECT event_id FROM due);
    UPDATE outbox_events SET lease_owner=NULL,lease_expires_at=NULL,published_at=now()
      WHERE lease_owner='local' AND attempts=1 RETURNING 'delivered';
    SELECT count(*) FROM audit_events;
    ROLLBACK;
    """)
    if result.splitlines() != ["delivered", "1"]:
        raise AssertionError("account, audit or outbox regression")

    for statement in (
        "DELETE FROM po_business.reservations",
        "UPDATE po_business.audit_events SET action='forged'",
        "DELETE FROM po_business.reservation_payment_projections",
        "TRUNCATE po_business.reservation_price_snapshots",
        "INSERT INTO po_business.channel_providers DEFAULT VALUES",
        "DELETE FROM po_business.forecast_models",
        "CREATE TABLE po_business.unauthorized(id int)",
    ):
        expect_error(runtime, statement + ";", "42501")

    if runtime(f"""SELECT has_table_privilege('{role}', 'po_business.reservations','UPDATE')
        AND has_table_privilege('{role}', 'po_business.reservation_versions','INSERT')
        AND NOT has_table_privilege('{role}', 'po_business.reservation_versions','UPDATE,DELETE,TRUNCATE')
        AND NOT has_table_privilege('{role}', 'po_business.channel_capabilities','INSERT,UPDATE,DELETE')
        AND NOT has_any_column_privilege('{role}', 'po_business.audit_events','UPDATE');""") != "t":
        raise AssertionError("incorrect lifecycle privileges")
    print(f"{role}: readiness, session, audit, worker and access denials verified", flush=True)


def run(db):
    database = seeded_database(db)
    api, worker = "cf_property_operations_api", "cf_property_operations_worker"

    def apply(sql):
        return db.sql(database, sql)

    for bad in (api, "bad';select 1", "", "a" * 64, "public", "pg_monitor", "po_process"):
        try:
            render(api, bad)
        except ValueError:
            continue
        raise AssertionError("invalid or shared database login accepted")
    pair = render(api, worker)
    roles = ("po_process", "candidate_writer", api, worker)
    passwords = {role: secrets.token_hex(24) for role in roles}
    expect_error(apply, pair, "P0001")
    for role in roles:
        apply(f"CREATE ROLE {role} LOGIN PASSWORD '{passwords[role]}';")
    # Staging uses a separate operator to provision non-Business scopes. This
    # test gives those logins schema visibility only outside po_business.
    apply(f"GRANT USAGE ON SCHEMA public,po_owner TO {api},{worker};")
    for sql in (fixture_access("po_process"), fixture_access("candidate_writer"), pair):
        apply(sql)
        apply(sql)
    for role in roles:
        verify(db, database, role, passwords[role])
    expect_error(lambda sql: db.sql("postgres", sql), pair, "P0001")
    # Table REVOKE clears stale direct grants, but not a PUBLIC column grant.
    apply("GRANT UPDATE(action) ON po_business.audit_events TO PUBLIC;")
    expect_error(apply, pair, "P0001")
    apply(f"REVOKE UPDATE(action) ON po_business.audit_events FROM PUBLIC; "
          f"REVOKE SELECT ON po_business.reservations FROM {api}; REVOKE USAGE ON SCHEMA po_owner FROM {worker};")
    expect_error(apply, pair, "P0001")
    if apply(f"SELECT has_table_privilege('{api}','po_business.reservations','SELECT');") != "f":
        raise AssertionError("worker readiness failure committed partial API grants")
    apply(f"GRANT USAGE ON SCHEMA po_owner TO {worker}; ALTER ROLE {worker} CREATEDB;")
    expect_error(apply, pair, "P0001")
    apply(f"ALTER ROLE {worker} NOCREATEDB; CREATE TABLE po_business.owned_probe(id int); "
          f"ALTER TABLE po_business.owned_probe OWNER TO {worker};")
    expect_error(apply, pair, "P0001")
    print("Wrong database, missing, privileged and owning roles and PUBLIC excess refused. Pair rollback verified.",
          flush=True)


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--pg-bin")
    args = parser.parse_args()
    with isolated(args.pg_bin) as sandbox:
        run(sandbox)
