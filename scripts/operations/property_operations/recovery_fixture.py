"""Synthetic one-writer handover drill. Creates only disposable local databases and JetStream."""
import argparse
import base64
import contextlib
import json
from pathlib import Path
import secrets
import socket

from broker import configuration, PREFIX, UPSTREAM
from catalogue import HERE, ORIGINS, baseline, write_catalogue
from offline import rehearse
from process_fixture import binaries, get, os_defaults, ports, process, ready, settings, streams, wait_for
from restore import TARGET, backup, verify
from sandbox import isolated
from snapshot import capture

LEASED = "01900000-0000-7000-8000-000000000020"
FIRST = "01900000-0000-7000-8000-000000000024"
DURING = "01900000-0000-7000-8000-000000000025"
SUBJECT = {"OWNER": "owner", "BUSINESS": "business_operations"}


def check(condition, problem):
    if not condition:
        raise RuntimeError(problem)


def role(db, database, name, schemas):
    password = secrets.token_hex(24)
    db.sql(database, f"""
    CREATE ROLE {name} LOGIN PASSWORD '{password}';
    GRANT USAGE ON SCHEMA {schemas} TO {name};
    GRANT SELECT,INSERT,UPDATE,DELETE ON ALL TABLES IN SCHEMA {schemas} TO {name};
    GRANT SELECT,USAGE ON ALL SEQUENCES IN SCHEMA {schemas} TO {name};
    """)
    if database == TARGET:
        db.sql(database, f"""REVOKE INSERT,UPDATE,DELETE ON public.goose_db_version,
          po_owner.goose_db_version,po_business.goose_db_version FROM {name};
          REVOKE USAGE ON SEQUENCE public.goose_db_version_id_seq,
          po_owner.goose_db_version_id_seq,po_business.goose_db_version_id_seq FROM {name};""")
    return {"PGUSER": name, "PGPASSWORD": password}


def run_as(db, database, login, sql):
    return db.run("psql", "-XqAt", "-v", "ON_ERROR_STOP=1", "-v", "VERBOSITY=verbose",
                  "-d", database, "-f", "-", variables=login, data=sql.encode()).decode().strip()


def probe(db, database, login, schema, permitted):
    statement = f"""UPDATE {schema}.idempotency_records SET attempts=attempts
                    WHERE idempotency_key='committed-key' RETURNING 1;"""
    try:
        result = run_as(db, database, login, statement)
    except RuntimeError as err:
        if not permitted and "(42501 " in str(err):
            return
        raise
    check(permitted and result == "1", "writer fence did not enforce expected SQL privilege")


def lease_probe(db, database, login, schema, permitted):
    # Match the real worker's due-row predicate. The old login also tries
    # to extend and acknowledge its active lease. Roll back even successful
    # probes so that only the real candidate worker can commit a delivery.
    table = f"{schema}.outbox_events"
    commands = [(FIRST, f"""
        WITH due AS (
          SELECT event_id FROM {table}
          WHERE published_at IS NULL AND dead_at IS NULL AND next_attempt_at<=now()
            AND (lease_expires_at IS NULL OR lease_expires_at<now())
          FOR UPDATE SKIP LOCKED)
        UPDATE {table} o SET lease_owner='handover-probe',lease_expires_at=now()+interval '30 seconds',
          attempts=o.attempts+1 FROM due WHERE o.event_id=due.event_id RETURNING o.event_id;""")]
    if database != TARGET:
        for change in ("lease_expires_at=lease_expires_at+interval '1 minute'",
                       "published_at=now(),lease_owner=NULL,lease_expires_at=NULL"):
            commands.append((LEASED, f"""UPDATE {table} SET {change}
                WHERE event_id='{LEASED}' AND published_at IS NULL AND lease_owner='frozen-worker'
                  AND lease_expires_at>now() RETURNING event_id;"""))
    for expected, sql in commands:
        try:
            result = run_as(db, database, login, "BEGIN; " + sql + " ROLLBACK;")
        except RuntimeError as err:
            if not permitted and "(42501 " in str(err):
                continue
            raise
        check(permitted and result == expected, "outbox lease fence or due-row selection failed")


def lease_snapshot(db, database, schema):
    result = db.sql(database, f"""SELECT to_jsonb(o) FROM {schema}.outbox_events o
      WHERE event_id='{LEASED}' AND published_at IS NULL AND lease_owner='frozen-worker'
        AND lease_expires_at>now();""")
    check(result, "expected the existing live lease")
    return result


def event(origin, schema, event_id):
    _, producer, _ = ORIGINS[origin]
    name = SUBJECT[origin] + ".handover_probe.v1"
    return f"""INSERT INTO {schema}.outbox_events
    (event_id,event_type,producer,aggregate_type,aggregate_id,subject,payload,occurred_at)
    VALUES ('{event_id}','{name}','{producer}','property','01900000-0000-7000-8000-000000000004',
            '{PREFIX}.{name}',jsonb_build_object('origin','{origin}'),now());"""


def source_fence(db, logins, freeze):
    verb, prep = ("REVOKE", "FROM") if freeze else ("GRANT", "TO")
    for origin, (database, _, _) in ORIGINS.items():
        name = logins[origin]["PGUSER"]
        db.sql(database, f"""
        {verb} INSERT,UPDATE,DELETE ON ALL TABLES IN SCHEMA public {prep} {name};
        {verb} USAGE ON ALL SEQUENCES IN SCHEMA public {prep} {name};
        REVOKE INSERT,UPDATE,DELETE ON public.goose_db_version FROM {name};
        REVOKE USAGE ON SEQUENCE public.goose_db_version_id_seq FROM {name};""")
        probe(db, database, logins[origin], "public", not freeze)
        lease_probe(db, database, logins[origin], "public", not freeze)


def freeze(db, spec):
    logins = {}
    for origin, (database, _, _) in ORIGINS.items():
        login = role(db, database, "source_" + origin.lower(), "public")
        run_as(db, database, login, event(origin, "public", FIRST))
        logins[origin] = login
        lease_probe(db, database, login, "public", True)
    source_fence(db, logins, True)
    manifest = {o: capture(db, s["database"], "public", o, s["objects"], db.base / "frozen" / o)
                for o, s in spec["origins"].items()}
    print("Both source writers blocked by SQLSTATE 42501 before capture", flush=True)
    return logins, manifest


def activate(db, logins):
    for origin, (database, _, _) in ORIGINS.items():
        probe(db, database, logins[origin], "public", False)
    check(db.sql(TARGET, "UPDATE po_fence.owner SET active=true WHERE NOT active AND NOT dirty RETURNING 1;") == "1",
          "unexpected prior target write")


def rollback_probe(db, spec, logins, manifest, candidate):
    activate(db, logins)
    for origin, (database, _, schema) in ORIGINS.items():
        lease_probe(db, database, logins[origin], "public", False)
        lease_probe(db, TARGET, candidate, schema, True)
    # A rolled back transaction may run the trigger, but must not consume
    # the safe rollback point. A committed transaction is tested separately.
    run_as(db, TARGET, candidate, """BEGIN; UPDATE po_owner.idempotency_records
           SET attempts=attempts+1 WHERE idempotency_key='committed-key'; ROLLBACK;""")
    check(db.sql(TARGET, "UPDATE po_fence.owner SET active=false WHERE active AND NOT dirty RETURNING 1;") == "1",
          "clean rollback blocked")
    for origin, entity in spec["origins"].items():
        probe(db, TARGET, candidate, entity["schema"], False)
        lease_probe(db, TARGET, candidate, entity["schema"], False)
        verify(db, entity["database"], "public", origin, entity, manifest[origin], "rollback_" + origin)
    source_fence(db, logins, False)
    source_fence(db, logins, True)
    for origin, entity in spec["origins"].items():
        verify(db, entity["database"], "public", origin, entity, manifest[origin], "refrozen_" + origin)
    activate(db, logins)
    print("Clean rollback, source re-freeze and handover verified", flush=True)


def js_request(port, user, password, subject, body):
    """Use a scoped control connection to inspect actual broker data."""
    with socket.create_connection(("127.0.0.1", port), timeout=5) as conn, conn.makefile("rb") as reader:
        check(reader.readline().startswith(b"INFO "), "missing NATS INFO")
        auth = json.dumps({"user": user, "pass": password, "verbose": False}).encode()
        raw = json.dumps(body).encode()
        conn.sendall(b"CONNECT " + auth + b"\r\nSUB _INBOX.check 1\r\n" +
                     f"PUB $JS.API.STREAM.{subject} _INBOX.check {len(raw)}\r\n".encode() + raw + b"\r\n")
        while True:
            line = reader.readline()
            if line.startswith(b"MSG _INBOX.check "):
                answer = json.loads(reader.read(int(line.split()[-1])))
                check("error" not in answer, "JetStream rejected inspection")
                return answer
            if line == b"PING\r\n":
                conn.sendall(b"PONG\r\n")
            else:
                check(line.startswith((b"+OK", b"INFO ")), "JetStream handshake failed")


def inspect_broker(port, password, count):
    for origin, area in SUBJECT.items():
        stream = f"{PREFIX}_{area}".upper()
        info = js_request(port, "observer", password, "INFO." + stream, {})
        check(info["state"]["messages"] == count, "unexpected stream count, possible duplicate")
        for seq, identifier in enumerate((FIRST, DURING)[:count], 1):
            item = js_request(port, "observer", password, "MSG.GET." + stream, {"seq": seq})["message"]
            envelope = json.loads(base64.b64decode(item["data"]))
            headers = base64.b64decode(item["hdrs"]).decode().lower().splitlines()
            check(item["subject"] == f"{PREFIX}.{area}.handover_probe.v1"
                  and envelope["event_id"] == identifier and envelope["producer"] == ORIGINS[origin][1]
                  and envelope["payload"] == {"origin": origin} and f"nats-msg-id: {identifier}" in headers,
                  "origin event identity changed")


def retained(db, database, schema):
    # Compare complete original receipts, published events, pending leases and
    # consumer watermarks. The released row can change delivery columns only.
    value = db.sql(database, f"""
    SELECT jsonb_build_array(
       (SELECT jsonb_agg(r ORDER BY r.id) FROM {schema}.idempotency_records r
          WHERE idempotency_key IN ('committed-key','pending-key')),
       (SELECT jsonb_agg(r ORDER BY r.event_id) FROM {schema}.outbox_events r
          WHERE event_id NOT IN ('{FIRST}','{DURING}')),
       (SELECT jsonb_agg(r ORDER BY r.consumer,r.event_id) FROM {schema}.processed_events r),
       (SELECT jsonb_build_array(event_id,event_type,producer,aggregate_type,aggregate_id,
              occurred_at,payload,subject) FROM {schema}.outbox_events WHERE event_id='{FIRST}')
    );""")
    receipts, original, consumed, released = json.loads(value)
    check(len(receipts) == len(original) == 2 and len(consumed) == 1 and released[0] == FIRST,
          "missing source evidence")
    return value


def published(db, identifier):
    return all(db.sql(TARGET, f"SELECT published_at IS NOT NULL FROM {schema}.outbox_events "
                      f"WHERE event_id='{identifier}';") == "t" for _, _, schema in ORIGINS.values())


def record_during_outage(db, login):
    for origin, (_, _, schema) in ORIGINS.items():
        run_as(db, TARGET, login, f"""BEGIN;
        INSERT INTO {schema}.idempotency_records
          (id,scope,caller_type,caller_id,idempotency_key,request_hash,status,response_code,response_body,expires_at)
        SELECT '01900000-0000-7000-8000-000000000026',scope,caller_type,caller_id,
               'cutover-command',repeat('b',64),'COMPLETED',201,convert_to('{origin}','UTF8'),expires_at
          FROM {schema}.idempotency_records WHERE idempotency_key='committed-key';
        {event(origin, schema, DURING)}
        COMMIT;""")
        check(db.sql(TARGET, f"SELECT published_at IS NULL FROM {schema}.outbox_events WHERE event_id='{DURING}';") == "t",
              "outage event was not retained")


def relay(db, paths, login):
    worker, port, monitor, unused = ports(4)
    cfg, bootstrap, urls = configuration(db.base, port, monitor)
    observer = secrets.token_hex(24)
    setup = json.loads(cfg.read_text(encoding="utf-8"))
    requests = [f"$JS.API.STREAM.{action}.{PREFIX.upper()}_{area.upper()}"
                for action in ("INFO", "MSG.GET") for area in SUBJECT.values()]
    setup["authorization"]["users"].append({"user": "observer", "password": observer,
        "permissions": {"publish": requests, "subscribe": ["_INBOX.check"]}})
    cfg.write_text(json.dumps(setup), encoding="utf-8")
    keys, _, _ = settings(urls, f"http://127.0.0.1:{unused}")
    env = os_defaults() | keys | login | {"GOMAXPROCS": "1", "GOMEMLIMIT": "320MiB",
        "HTTP_ADDR": f"127.0.0.1:{worker}",
        "DATABASE_URL": f"postgres://{login['PGUSER']}@127.0.0.1:{db.env['PGPORT']}/{TARGET}?sslmode=disable"}

    def broker():
        return process(db.base, paths["nats-server"], "-c", cfg, env=os_defaults())

    def health():
        return get(monitor, "/healthz")[0] == 200

    with contextlib.ExitStack() as stack:
        first = stack.enter_context(contextlib.ExitStack())
        children = {"nats": first.enter_context(broker())}
        wait_for(health, children, "broker startup")
        for area, subjects in UPSTREAM.items():
            name = f"{PREFIX}_{area}".upper()
            js_request(port, "bootstrap", bootstrap, "CREATE." + name, {
                "name": name, "storage": "file", "subjects": [PREFIX + "." + s for s in subjects]})
        children["worker"] = stack.enter_context(process(db.base, paths["worker"], env=env))
        wait_for(lambda: ready(worker) and streams(monitor), children, "candidate worker")
        wait_for(lambda: published(db, FIRST), children, "original outbox deliveries")
        inspect_broker(port, observer, 1)
        first.close()
        del children["nats"]
        wait_for(lambda: get(worker, "/ready")[0] == 503, children, "worker not-ready during outage")
        record_during_outage(db, login)
        check(db.sql(TARGET, "SELECT active AND dirty FROM po_fence.owner;") == "t",
              "accepted writes must block rollback immediately")
        check(db.sql(TARGET, "UPDATE po_fence.owner SET active=false WHERE active AND NOT dirty RETURNING 1;") == "",
              "broker unavailability must never permit a dirty rollback")
        children["nats"] = stack.enter_context(broker())
        wait_for(health, children, "restarted broker")
        wait_for(lambda: ready(worker) and streams(monitor), children, "reconnected candidate worker")
        wait_for(lambda: published(db, DURING), children, "post-cutover outbox deliveries")
        inspect_broker(port, observer, 2)
        print("JetStream restart verified original and outage IDs in each stream", flush=True)


def stop_and_restore(db, candidate, logins):
    # Compare-and-set rollback refuses a dirty release. Stop and retain both
    # sides. A blind route flip would lose the accepted cutover-command.
    check(db.sql(TARGET, "UPDATE po_fence.owner SET active=false WHERE active AND NOT dirty RETURNING 1;") == "",
          "unsafe rollback allowed")
    check(db.sql(TARGET, "UPDATE po_fence.owner SET active=false WHERE active AND dirty RETURNING 1;") == "1",
          "first target write did not trip the recovery boundary")
    for origin, (database, _, schema) in ORIGINS.items():
        probe(db, database, logins[origin], "public", False)
        probe(db, TARGET, candidate, schema, False)
    backup(db, TARGET, "forward_recovery")
    for origin, (database, _, schema) in ORIGINS.items():
        before = retained(db, database, "public")
        for name in (TARGET, "forward_recovery"):
            check(retained(db, name, schema) == before, "source evidence changed")
            check(db.sql(name, f"""
              SELECT count(*) FROM {schema}.idempotency_records
              WHERE idempotency_key='cutover-command' AND response_code=201
                AND response_body=convert_to('{origin}','UTF8') AND status='COMPLETED';""") == "1",
                  "committed command missing from recovery")
            check(db.sql(name, f"""SELECT count(*) FROM {schema}.outbox_events
                     WHERE event_id IN ('{FIRST}','{DURING}') AND published_at IS NOT NULL;""") == "2",
                  "acknowledgement state missing")
            check(db.sql(name, "SELECT dirty AND NOT active FROM po_fence.owner;") == "t",
                  "restore did not preserve the fence")
    print("Blocked rollback after a target write. Both writers fenced. Latest target restore matched.", flush=True)


def run(db, paths):
    spec = baseline(db)
    write_catalogue(spec, check=True)
    state = {}

    def prepare(cluster, schema):
        state["leases"] = {o: lease_snapshot(cluster, dbname, "public")
                           for o, (dbname, _, _) in ORIGINS.items()}
        state["logins"], state["manifest"] = freeze(cluster, schema)

    options = argparse.Namespace(empty=False, save=None, snapshot=None)
    rehearse(db, spec, options, before_capture=prepare)
    db.sql(TARGET, (HERE / "fence.sql").read_text(encoding="utf-8"))
    candidate = role(db, TARGET, "candidate_writer", "public,property_operations,po_owner,po_business")
    rollback_probe(db, spec, state["logins"], state["manifest"], candidate)
    print("Both old writers denied outbox claim, lease extension and acknowledgement with SQLSTATE 42501", flush=True)
    relay(db, paths, candidate)
    stop_and_restore(db, candidate, state["logins"])
    for origin, (database, _, schema) in ORIGINS.items():
        for name, namespace in ((database, "public"), (TARGET, schema), ("forward_recovery", schema)):
            check(lease_snapshot(db, name, namespace) == state["leases"][origin],
                  "outbox lease identity changed across handover")
    print("Original live leases matched in both sources, candidate and forward restore", flush=True)


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--pg-bin", type=Path)
    parser.add_argument("--nats-bin", type=Path)
    parser.add_argument("--port", type=int, default=0)
    args = parser.parse_args()
    with isolated(args.pg_bin, args.port) as db:
        run(db, binaries(db, args.nats_bin))


if __name__ == "__main__":
    main()
