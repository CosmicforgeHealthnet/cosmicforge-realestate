"""Prove that the passwordless migrations changed the imported records only where they say they do.

The database is copied just before the change. Every imported table, sequence, financial total and
schema object is then compared with that copy. The few intended differences are listed here in full;
anything else stops the rehearsal.
"""
import json

from catalogue import HERE, ORIGINS, current, digest, inspect, tables, validate_history
from checks import aggregates, ancestry
from fixtures import canonical
from restore import TARGET, backup
from snapshot import measure

COPY = "before_passwordless"
CLOSED = "CLOSED_BY_MIGRATION"

# table: (the timestamp that ends an unfinished password step, which rows it ends)
ENDED = {
    "OWNER": {"auth_challenges": ("invalidated_at", """consumed_at IS NULL AND invalidated_at IS NULL
        AND (purpose='PASSWORD_RESET' OR purpose='LOGIN_MFA' AND context->>'auth_method'='PASSWORD')""")},
    "BUSINESS": {"business_mfa_challenges": ("consumed_at", "consumed_at IS NULL")},
}
REMOVED = {
    "OWNER": {"owner_accounts": {"password_hash", "password_changed_at"}},
    "BUSINESS": {"business_credentials": None},  # the whole table
}
# New columns and the value that every imported row must have in them.
ADDED = {
    "OWNER": {},
    "BUSINESS": {"business_accounts": {"person_id": "IS NULL"}, "organisations": {"platform_hold": "=''"},
                 "listings": {"platform_hold": "=false"}},
}
# PostgreSQL 18 catalogue delta for owner 45–46 and business 61–63, reviewed against
# the origin migrations on a fresh isolated database. Keep this independent
# of the upgraded database, including index predicates and validation flags.
MARKET = json.loads((HERE / "market_desk_schema.json").read_text(encoding="utf-8"))
NEW = {"OWNER": {"account_recoveries", *MARKET["OWNER"]["new"]}, "BUSINESS": {"platform_decisions", *MARKET["BUSINESS"]["new"]}}


def check_market_tables(before, after, changes):
    """Apply only the reviewed index and constraint changes to the old definitions."""
    for name, changes_by_kind in changes.items():
        expected = dict(before[name])
        for kind, delta in changes_by_kind.items():
            items = dict(expected.get(kind, {}))
            for key in delta["removed"]:
                del items[key]
            if items.keys() & delta["added"].keys():
                raise ValueError(f"{name}: unexpected replacement of a {kind} entry")
            items.update(delta["added"])
            expected[kind] = items
        if after.get(name) != expected:
            raise ValueError(f"unexpected market desk definition for {name}")


def names(objects, table):
    return [c["name"] for c in objects["relation"][table]["columns"]]


def structure(origin, before, after):
    """Reject all changes outside the specified origin migration effects."""
    market = MARKET[origin]
    functions = dict(after["function"])
    for name, fingerprint in market["functions"].items():
        body = functions.pop(name, "")
        if digest(body.replace("\r\n", "\n")) != fingerprint:
            raise ValueError(f"{origin}: unexpected market function definition for {name}")
    expected = dict(before["function"])
    for name, versions in market.get("replaced", {}).items():
        # Both the text that was replaced and the text that replaced it are reviewed.
        found = [digest(side.pop(name, "").replace("\r\n", "\n")) for side in (expected, functions)]
        if found != versions:
            raise ValueError(f"{origin}: unexpected replacement of {name}")
    if functions != expected:
        raise ValueError(f"{origin}: unexpected function change")
    for kind in ("type", "extension"):
        if before[kind] != after[kind]:
            raise ValueError(f"{origin}: unexpected change of a {kind}")
    old, new = before["relation"], after["relation"]
    gone = {t for t, columns in REMOVED[origin].items() if columns is None}
    if set(old) - set(new) != gone or set(new) - set(old) != NEW[origin]:
        added = sorted(set(new) - set(old) - NEW[origin])
        missing = sorted(NEW[origin] - set(new))
        removed = sorted(set(old) - set(new) - gone)
        retained = sorted(gone & set(new))
        raise ValueError(f"{origin}: unexpected tables were added or removed "
                         f"(added={added}, missing={missing}, removed={removed}, retained={retained})")
    altered = {name for name in set(old) & set(new) if old[name] != new[name]}
    allowed = {*REMOVED[origin], *ADDED[origin], *ENDED[origin]} - gone
    if origin == "OWNER":
        allowed.add("auth_sessions")  # accepts sessions that began with an e-mailed code
    for table, fingerprint in market["new"].items():
        if digest(new[table]) != fingerprint:
            raise ValueError(f"{origin}: unexpected new table definition for {table}")
    check_market_tables(old, new, market["changes"])
    allowed.update(market["changes"])
    if not altered <= allowed:
        raise ValueError(f"{origin}: unexpected definition change of {sorted(altered - allowed)}")
    for table in altered:
        lost, gained = set(names(before, table)) - set(names(after, table)), set(names(after, table)) - set(names(before, table))
        if lost != REMOVED[origin].get(table, set()) or gained != set(ADDED[origin].get(table, ())):
            raise ValueError(f"{origin}: unexpected columns in {table}")


def rows(db, database, schema, selection, dest):
    """Digest and count of each selected, sorted table."""
    dest.mkdir(parents=True)
    copies = [f"""\\copy (SELECT q.* FROM ({' '.join(query.split())}) AS q ORDER BY q::text COLLATE "C") TO '{name}.copy'"""
              for name, query in selection.items()]
    db.sql(database, "\n".join(["BEGIN ISOLATION LEVEL REPEATABLE READ READ ONLY;",
                                f'SET LOCAL search_path TO "{schema}";', *copies, "COMMIT;"]), cwd=dest)
    return {name: measure(dest / (name + ".copy")) for name in selection}


def sequences(db, database, schema, objects):
    found = [n for n, o in objects["relation"].items() if o["kind"] == "S" and n != "goose_db_version_id_seq"]
    if not found:
        return []
    return db.sql(database, "\n".join(f"""SELECT '{n}',last_value,is_called FROM "{schema}"."{n}";""" for n in sorted(found)))


def selections(origin, objects, migrations, started):
    """The same question for both databases, in the columns that both have."""
    before, after = {}, {}
    for table in tables(objects):
        dropped = REMOVED[origin].get(table, set())
        if dropped is None:
            continue
        ended = ENDED[origin].get(table)
        columns = [f'"{c}"' for c in names(objects, table) if c not in dropped and not (ended and c == ended[0])]
        text = f'SELECT {",".join(columns)}%s FROM "{table}"'
        if table == "goose_db_version":
            before[table] = after[table] = text % "" + f" WHERE version_id<={migrations}"
        elif ended:
            column, rule = ended
            before[table] = text % f",CASE WHEN {rule} THEN '{CLOSED}' ELSE {column}::text END"
            after[table] = text % f",CASE WHEN {column}>='{started}' THEN '{CLOSED}' ELSE {column}::text END"
        else:
            before[table] = after[table] = text % ""
    return before, after


def compare(db, spec, started, *, database=TARGET, label="upgraded"):
    """Every imported row survived, apart from the password hashes and unfinished password steps."""
    totals = {}
    for origin, entity in spec["origins"].items():
        schema, objects = entity["schema"], entity["objects"]
        validate_history(db, database, schema, current(schema))
        updated = inspect(db, database, schema)
        structure(origin, objects, updated)
        first, second = selections(origin, objects, len(entity["migrations"]), started)
        base = db.base / label / schema
        old, new = rows(db, COPY, schema, first, base / "before"), rows(db, database, schema, second, base / "after")
        if old != new:
            raise ValueError(f"{origin}: records changed in {sorted(t for t in old if old[t] != new[t])}")
        if sequences(db, COPY, schema, objects) != sequences(db, database, schema, objects):
            raise ValueError(f"{origin}: sequence values changed")
        if (aggregates(db, COPY, schema, origin, objects) != aggregates(db, database, schema, origin, objects)
                or ancestry(db, COPY, schema, origin) != ancestry(db, database, schema, origin)):
            raise ValueError(f"{origin}: financial totals or property structure changed")
        checks = [f'SELECT count(*) FROM "{schema}"."{t}" WHERE ({c} {rule}) IS NOT TRUE;'
                  for t, fields in ADDED[origin].items() for c, rule in fields.items()]
        checks += [f'SELECT count(*) FROM "{schema}"."{t}";' for t in sorted(NEW[origin])]
        checks.append(f"""SELECT count(*) FROM information_schema.columns WHERE table_schema='{schema}'
                          AND (column_name LIKE '%password%' OR table_name LIKE '%password%');""")
        if set(db.sql(database, "\n".join(checks)).splitlines()) != {"0"}:
            raise ValueError(f"{origin}: a new column has a value or password data remains")
        totals[origin] = sum(r["rows"] for r in new.values())
    return totals


def identical(db, first, second):
    """A restored copy has exactly the same objects, rows and sequences in every schema."""
    schemas = db.sql(first, """SELECT nspname FROM pg_namespace WHERE nspname !~ '^pg_' AND nspname<>'information_schema'
                               ORDER BY nspname;""").splitlines()
    total = 0
    for schema in schemas:
        sides = []
        for database in (first, second):
            objects = inspect(db, database, schema)
            # PostgreSQL rewrites the text of a view when it is restored, so views are compared by their rows.
            views = {n: o for n, o in objects["relation"].items() if o["kind"] == "v"}
            chosen = {t: f'SELECT * FROM "{t}"' for t in [*tables(objects), *views]}
            objects["relation"] = {n: {"kind": "v", "columns": [c["name"] for c in o["columns"]]} if n in views else o
                                   for n, o in objects["relation"].items()}
            found = rows(db, database, schema, chosen, db.base / "identical" / database / schema)
            sides.append((digest(objects), found, sequences(db, database, schema, objects)))
        if sides[0] != sides[1]:
            raise ValueError(f"{schema}: the restored copy differs from its source")
        total += sum(r["rows"] for r in sides[0][1].values())
    return total


def snapshot(db):
    """The copy that an operator keeps: the only way back to the password schemas."""
    backup(db, TARGET, COPY)
    return db.sql(TARGET, "SELECT clock_timestamp();")


def interruption(db):
    """Stop the upgrade inside each origin in turn. The caller then finishes and compares it."""
    # An object in the way makes one migration fail after the ones before it have been committed.
    # Owner must reach the complete current chain before Business starts.
    # The two obstruction points themselves are fixed historical versions.
    for origin, table, owner, business in (("OWNER", "account_recoveries", 42, 58),
                                           ("BUSINESS", "platform_decisions", current("po_owner"), 59)):
        schema = ORIGINS[origin][2]
        db.sql(TARGET, f'CREATE TABLE "{schema}"."{table}"(blocker integer);')
        try:
            canonical(db, existing=True)
        except RuntimeError:
            pass
        else:
            raise ValueError("the obstructed upgrade was expected to stop")
        validate_history(db, TARGET, "po_owner", owner)
        validate_history(db, TARGET, "po_business", business)
        if db.sql(TARGET, "SELECT to_regclass('property_operations.accounts') IS NULL;") != "t":
            raise ValueError("canonical migrations ran after an origin had failed")
        db.sql(TARGET, f'DROP TABLE "{schema}"."{table}";')
    print("Upgrade stopped once inside Owner and once inside Business", flush=True)


def notices_change(db, spec, started, database):
    """A comparison is only worth something if it fails. Change one record in a disposable copy."""
    db.sql(database, """SET session_replication_role=replica;
        UPDATE po_business.financial_obligations SET category='altered' WHERE source_reference='acme-1';""")
    try:
        compare(db, spec, started, database=database, label="altered")
    except ValueError as err:
        if "financial_obligations" in str(err):
            return
        raise
    raise ValueError("an altered financial record was not noticed")


def summary(totals):
    return json.dumps({k.lower(): v for k, v in totals.items()}, sort_keys=True)
