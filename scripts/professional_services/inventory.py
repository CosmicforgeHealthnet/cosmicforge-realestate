#!/usr/bin/env python3
"""Inventory of professional-services-service at the current tree (or --root).

Reads the source, not documentation: migrations with digests, tables, routes,
emitted and consumed events, tests and dependency call sites.
"""
import argparse, hashlib, json, pathlib, re, subprocess

ap = argparse.ArgumentParser()
ap.add_argument("--root", default=str(pathlib.Path(__file__).resolve().parents[2]))
ap.add_argument("--out")
a = ap.parse_args()
root = pathlib.Path(a.root)
svc = root / "services/professional-services-service"


def go_files(tests=False):
    for p in sorted(svc.rglob("*.go")):
        if p.name.endswith("_test.go") == tests:
            yield p


def git(*args):
    return subprocess.run(["git", "-C", str(root), *args], capture_output=True, text=True, check=True).stdout.strip()


migrations, tables = [], {}
for p in sorted((svc / "migrations").glob("*.sql")):
    text = p.read_text()
    migrations.append({"file": p.name, "sha256": hashlib.sha256(p.read_bytes()).hexdigest()})
    up = text.split("-- +goose Down")[0]
    for t in re.findall(r"CREATE TABLE (?:IF NOT EXISTS )?([a-z_]+)", up):
        tables.setdefault(t, p.name)

contract = {}


def load(path):
    text = path.read_text()
    try:
        return json.loads(text)
    except ValueError:
        import yaml
        return yaml.safe_load(text)


for kind, f in (("public", "contracts/public/openapi/professional-services.yaml"),
                ("internal", "contracts/internal/openapi/professional-services-service-domain.yaml")):
    doc = load(root / f)
    ops = [f"{m.upper()} {path}" for path, item in doc["paths"].items() for m in item if m in ("get", "post", "put", "patch", "delete")]
    contract[kind] = sorted(ops)

source = "\n".join(p.read_text() for p in go_files())
events = sorted(p.name.removesuffix(".schema.json") for p in (root / "contracts/events/professionals").glob("*.schema.json"))
tests = sorted({m for p in list(go_files(True)) for m in re.findall(r"^func (Test\w+)", p.read_text(), re.M)})
calls = {name: sorted({str(p.relative_to(root)) for p in go_files() if re.search(rx, p.read_text())})
         for name, rx in {"verification": r"/internal/v1/verifications", "media": r"MediaMetadata|VerifyEvidence|ShareMediaWith|/internal/v1/media",
                          "business": r"CallBusiness|PartnerTransition", "owner": r"CallOwner|rt\.Owner", "vendor_artisan": r"vendor-artisan|s\.provider",
                          "payment": r"/internal/v1/(locked-quotes|payment-intents|wallets)", "notification": r"/internal/v1/notifications"}.items()}
out = {"commit": git("rev-parse", "HEAD"), "tree": git("rev-parse", "HEAD^{tree}"), "migration_head": len(migrations), "migrations": migrations, "tables": tables,
       "public_operations": contract["public"], "internal_operations": contract["internal"], "event_schemas": events,
       "tests": tests, "dependency_call_sites": calls,
       "counts": {"migrations": len(migrations), "tables": len(tables), "public_operations": len(contract["public"]), "internal_operations": len(contract["internal"]),
                  "event_schemas": len(events), "tests": len(tests)}}
text = json.dumps(out, indent=1) + "\n"
if a.out:
    pathlib.Path(a.out).write_text(text)
print(json.dumps(out["counts"]))
