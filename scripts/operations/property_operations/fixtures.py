"""Fast seed-only target for local API tests. Full migration verification lives in offline.py."""
from catalogue import ORIGINS, ROOT, chain, validate_history
from restore import TARGET
from sandbox import Sandbox


def canonical(db, *, existing=False):
    service = ROOT / "services" / "property-operations-service"
    versions = sorted(int(p.name.split("_")[0]) for p in (service / "migrations").glob("*.sql"))
    if versions != list(range(1, len(versions) + 1)) or len(versions) < 3:
        raise ValueError("unexpected Property Operations migration history")
    db.migrate(TARGET, service, existing=existing)
    validate_history(db, TARGET, "public", len(versions))
    for _, source, namespace in ORIGINS.values():
        validate_history(db, TARGET, namespace, len(chain(source)["migrations"]))
    return len(versions)


def seeded_database(db: Sandbox):
    """Call only within 'with sandbox.isolated() as db'. No logins, custom roles or sample users."""
    if not isinstance(db, Sandbox):
        raise TypeError("disposable PostgreSQL required")
    canonical(db)
    return TARGET
