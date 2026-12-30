"""Property Operations PO-02/11 command line. Always starts an isolated PostgreSQL 18 cluster."""
import argparse
import json
from pathlib import Path
import shutil

from catalogue import HERE, ROOT, baseline, dumps, write_catalogue
from fixtures import canonical
import passwordless
import people as sign_ins
from paid_supply import seed, verify_paid
from restore import TARGET, backup, load, prepare, verify
from sandbox import isolated
from snapshot import capture, read, save


def fixture(db, origin, item):
    database = item["database"]
    db.sql(database, (HERE / (origin.lower() + ".sql")).read_text(encoding="utf-8"))
    sample = (HERE / "shared_fixture.sql").read_text(encoding="utf-8")
    db.sql(database, sample.replace(":service", "'" + item["service"] + "'"))


def audit(db, database, populated):
    raw = db.sql(database, """
      SELECT json_build_object(
        'sealed',(SELECT count(*) FROM po_import.source WHERE phase='SEALED'),
        'failures',(SELECT count(*) FROM po_import.failures),
        'pending',(SELECT count(*) FROM po_import.failures WHERE NOT resolved),
        'copied',(SELECT sum(row_count) FROM po_import.batches),
        'batches',(SELECT count(*) FROM po_import.batches),
        'public_access',(SELECT count(*) FROM pg_namespace n,aclexplode(n.nspacl) a
          WHERE n.nspname IN ('po_owner','po_business','po_import') AND a.grantee=0),
        'accounts',(SELECT count(*) FROM po_import.account_refs),
        'account_reviews',(SELECT count(*) FROM po_import.account_refs WHERE state='QUARANTINED'),
        'properties',(SELECT count(*) FROM po_import.property_refs),
        'shared_property_refs',(SELECT count(*) FROM po_import.property_refs WHERE shared_source_id AND state='UNLINKED'),
        'link_errors',(SELECT count(*) FROM po_import.property_refs WHERE state='INVALID_SCOPE'),
        'qualified_conflict_fixture',EXISTS(SELECT FROM po_owner.properties p
          JOIN po_business.inventory_nodes b ON b.id=p.id AND b.kind='PROPERTY' AND b.name=p.title
          JOIN po_import.property_refs a ON a.origin='OWNER' AND a.source_property_id=p.id
          JOIN po_import.property_refs c ON c.origin='BUSINESS' AND c.source_property_id=b.id
          JOIN po_owner.ownership_records o ON o.property_id=p.id AND o.is_primary AND o.status='CONFLICT'
          JOIN po_owner.ownership_parties s ON s.ownership_record_id=o.id AND s.party_role='CO_OWNER' AND s.share_bps=4000
          WHERE a.state='UNLINKED' AND c.state='UNLINKED' AND a.shared_source_id AND c.shared_source_id
            AND a.source_workspace_id=p.owner_account_id AND c.source_workspace_id=b.organisation_id
            AND property_operations.verified_property_source('OWNER',p.owner_account_id,NULL::uuid,p.id) IS NULL),
        'legacy_public',(SELECT count(*) FROM pg_tables WHERE schemaname='public'
                         AND tablename NOT IN ('audit_events','goose_db_version','idempotency_records',
                                               'outbox_events','processed_events',
                                               'ownesto_profiles','ownesto_contact_codes')),
        'canonical_public',(SELECT count(*) FROM pg_tables WHERE schemaname='public'),
        'canonical_refs',(SELECT count(*) FROM property_operations.account_origins),
        'alias_mismatches',(SELECT count(*) FROM property_operations.account_origins a
                           FULL JOIN (SELECT * FROM po_import.account_refs
                                      WHERE substring(source_account_id::text,15,1)='7') r
                           USING (origin,source_account_id)
                           WHERE a.state IS DISTINCT FROM r.state OR a.account_id IS NOT NULL OR a.evidence_ref IS NOT NULL),
        'unexpected_effects',(SELECT count(*) FROM property_operations.accounts)
                             +(SELECT count(*) FROM property_operations.property_origins)
                             +(SELECT count(*) FROM property_operations.property_workspace_grants)
                             +(SELECT count(*) FROM property_operations.sessions)
                             +(SELECT count(*) FROM property_operations.legal_reviews)
                             +(SELECT count(*) FROM property_operations.legal_review_events)
                             +(SELECT count(*) FROM property_operations.risk_cases)
                             +(SELECT count(*) FROM property_operations.risk_case_events)
                             +(SELECT count(*) FROM property_operations.publication_rules)
                             +(SELECT count(*) FROM public.ownesto_profiles)
                             +(SELECT count(*) FROM public.ownesto_contact_codes)
                             +(SELECT count(*) FROM public.outbox_events)
                             +(SELECT count(*) FROM public.processed_events)
                             +(SELECT count(*) FROM public.idempotency_records),
        'audit_receipts',(SELECT count(*) FROM public.audit_events a JOIN po_import.source s USING(audit_id)
            WHERE a.action='origin.imported.v1' AND a.metadata->>'origin'=s.origin
              AND a.metadata->>'manifest'=s.manifest
              AND (a.metadata->>'rows')::bigint=(SELECT sum(row_count) FROM po_import.batches b WHERE b.origin=s.origin)),
        'mistaken_sessions',(SELECT count(*) FROM po_import.account_refs r
             WHERE property_operations.source_session_expiry(
                   r.origin,r.source_account_id,NULL::uuid,NULL::uuid,true) IS NOT NULL),
        'leased_events',(SELECT count(*) FROM (
            SELECT event_id FROM po_owner.outbox_events WHERE published_at IS NULL AND lease_owner IS NOT NULL
            UNION ALL
            SELECT event_id FROM po_business.outbox_events WHERE published_at IS NULL AND lease_owner IS NOT NULL
        ) e),
        'published_events',(SELECT count(*) FROM po_owner.outbox_events WHERE published_at IS NOT NULL)
                            +(SELECT count(*) FROM po_business.outbox_events WHERE published_at IS NOT NULL),
        'processed_events',(SELECT count(*) FROM po_owner.processed_events)
                            +(SELECT count(*) FROM po_business.processed_events),
        'pending_commands',(SELECT count(*) FROM po_owner.idempotency_records WHERE status='IN_PROGRESS')
                            +(SELECT count(*) FROM po_business.idempotency_records WHERE status='IN_PROGRESS')
      );""")
    summary = json.loads(raw)
    expected = {"sealed": 2, "pending": 0, "public_access": 0, "legacy_public": 0, "canonical_public": 7,
                "mistaken_sessions": 0, "unexpected_effects": 0, "alias_mismatches": 0, "audit_receipts": 2}
    if populated:
        expected.update(canonical_refs=9, accounts=9, account_reviews=2, properties=4, shared_property_refs=2,
                        qualified_conflict_fixture=True, link_errors=0,
                        failures=2, leased_events=2, published_events=2, processed_events=2, pending_commands=2)
    mismatches = [key for key, value in expected.items() if summary[key] != value]
    if mismatches:
        raise ValueError("origin references, failure journal or isolation mismatch: " + ", ".join(mismatches))
    return summary


def interrupted(db, origin, entity, source, sections):
    try:
        load(db, origin, entity, source, sections, inject=True)
    except RuntimeError as err:
        if "(22012 " not in str(err):
            raise
    else:
        raise ValueError("failed to exercise the transaction rollback")
    status = db.sql(TARGET, f"""SELECT EXISTS(
      SELECT FROM po_import.failures f WHERE f.origin='{origin}' AND NOT f.resolved
      AND f.sql_state='22012' AND f.batch>0
      AND EXISTS(SELECT FROM po_import.batches b WHERE b.origin=f.origin AND b.batch=f.batch-1)
      AND NOT EXISTS(SELECT FROM po_import.batches b WHERE b.origin=f.origin AND b.batch=f.batch));""")
    if status != "t":
        raise ValueError("interrupted batch recorded a receipt or lost its predecessor")


def rehearse(db, spec, args, *, before_capture=None, people=None):
    """Import both sources, make the passwordless change and prove the result. Returns the start of the change."""
    source_dir = db.base / "input"
    populated = not args.empty and not args.snapshot
    imported = {}
    if args.snapshot:
        imported = read(args.snapshot, source_dir, spec, args.sha256)
    db.create(TARGET)
    db.sql(TARGET, (HERE / "ledger.sql").read_text(encoding="utf-8"))
    if populated:
        for origin, entity in spec["origins"].items():
            fixture(db, origin, entity)
        sign_ins.seed(db, people or sign_ins.People())
    paid = seed(db) if getattr(args, "paid_supply", False) else None
    if paid:
        verify_paid(db, spec["origins"]["OWNER"]["database"], "public", paid)
    if before_capture:
        before_capture(db, spec)
    for origin, entity in spec["origins"].items():
        donor = capture(db, entity["database"], "public", origin, entity["objects"],
                        (db.base / "baseline" if args.snapshot else source_dir) / origin)
        source = imported.setdefault(origin, donor)
        sections = prepare(db, origin, entity, donor)
        if not args.snapshot:
            interrupted(db, origin, entity, source, sections)
        if load(db, origin, entity, source, sections) < 1:
            raise ValueError("expected work in initial import")
        if paid and origin == "OWNER":
            verify_paid(db, TARGET, entity["schema"], paid)
        if load(db, origin, entity, source, sections) != 0:
            raise ValueError("non-idempotent replay")
        verify(db, TARGET, entity["schema"], origin, entity, source, "imported")
        print(origin, "rows", sum(t["rows"] for t in source["tables"].values()),
              "finance groups", source["finance"]["groups"], "edges", source["inventory"]["edges"],
              "replayed batches 0", flush=True)
    # The copy is the rollback point. It has to be the source, to the row, before anything is removed.
    started = passwordless.snapshot(db)
    for origin, entity in spec["origins"].items():
        verify(db, passwordless.COPY, entity["schema"], origin, entity, imported[origin], "rollback_copy")
    passwordless.interruption(db)
    # The unified migrator must preserve both imported Goose journals.
    print(TARGET, "canonical Goose", canonical(db, existing=True), flush=True)
    canonical(db, existing=True)
    kept = passwordless.compare(db, spec, started)
    print("Passwordless change kept every imported record:", passwordless.summary(kept), flush=True)
    db.sql(TARGET, (HERE / "review.sql").read_text(encoding="utf-8"))
    receipt = (HERE / "publish_refs.sql").read_text(encoding="utf-8")
    db.sql(TARGET, receipt)
    db.sql(TARGET, receipt)
    summary = audit(db, TARGET, populated)
    if summary["copied"] != sum(t["rows"] for src in imported.values() for t in src["tables"].values()):
        raise ValueError("journal total differs from source snapshot")
    if paid:
        verify_paid(db, TARGET, "po_owner", paid)
    backup(db, TARGET, "recovery")
    restored = passwordless.identical(db, TARGET, "recovery")
    if passwordless.compare(db, spec, started, database="recovery", label="recovery") != kept:
        raise ValueError("the restored records differ from the migrated ones")
    print("Restored backup matches the migrated database,", restored, "rows", flush=True)
    if audit(db, "recovery", populated) != summary:
        raise ValueError("restored journal or reference counts differ")
    if paid:
        verify_paid(db, "recovery", "po_owner", paid)
        print("Verified paid Owner order, Provider invoice, 6 history versions, checkout receipt and",
              "one protected allocation through import, replay, canonical migration and restore.")
    if populated:
        passwordless.notices_change(db, spec, started, "recovery")
    if args.save:
        pin = save(source_dir, spec, imported)
        shutil.copytree(source_dir, args.save)
        print("snapshot.v1.json SHA-256", pin)
    print("verified backup, import, replay, recovery", dumps(summary))
    return started


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("command", choices=["catalogue", "check", "rehearse"])
    parser.add_argument("--pg-bin", type=Path, help="directory with the PostgreSQL 18 client and server binaries")
    parser.add_argument("--port", type=int, default=0, help="unused loopback port (allocated automatically by default)")
    mode = parser.add_mutually_exclusive_group()
    mode.add_argument("--paid-supply", action="store_true", help="include one funded synthetic Owner order")
    mode.add_argument("--empty", action="store_true", help="migrated baseline with only migration seeds")
    mode.add_argument("--snapshot", type=Path, help="authorized COPY-only local snapshot v1 directory")
    parser.add_argument("--sha256", help="separately verified snapshot.v1.json SHA-256")
    parser.add_argument("--save", type=Path, help="export synthetic snapshot into a new directory outside the repository")
    args = parser.parse_args()
    if args.command != "rehearse" and (args.empty or args.paid_supply or args.snapshot or args.sha256 or args.save):
        parser.error("data options require rehearse")
    if bool(args.snapshot) != bool(args.sha256):
        parser.error("--snapshot and --sha256 must be supplied together")
    if args.save and (args.snapshot or args.save.exists() or args.save.resolve().is_relative_to(ROOT)):
        parser.error("--save requires a new external directory and synthetic sources")
    with isolated(args.pg_bin, args.port) as db:
        spec = baseline(db)
        write_catalogue(spec, check=args.command != "catalogue")
        if args.command == "rehearse":
            rehearse(db, spec, args)


if __name__ == "__main__":
    main()
