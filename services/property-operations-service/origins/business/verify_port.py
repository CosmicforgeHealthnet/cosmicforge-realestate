#!/usr/bin/env python3
"""Check migrated Business code at the recorded source SHA. No remote access.

--seed creates missing copies only and refuses to replace diverged code.
The three composition files below intentionally use the shared service pool.
"""
import argparse
from pathlib import Path
import runpy
import subprocess


SOURCE = "12ede77a2df4c784309bd038a1b513e91fbe387f"
HERE = Path(__file__).resolve().parent
OLD = "services/business-operations-service"
NEW = "services/property-operations-service/origins/business"
PREFIX = b'github.com/CosmicforgeHealthnet/cosmicforge-realestate/'
COMPOSITION = {"internal/app/app.go", "internal/config/config.go", "internal/config/database.go"}


def adapt(name, data):
    if name.endswith(".go"):
        data = data.replace(PREFIX + OLD.encode() + b"/", PREFIX + NEW.encode() + b"/")
    # Origin-only middleware. Existing network requests still use the
    # original verifier. Only ServeCanonical/ServeInternal can bind requests.
    hooks = {
        # Approval notices keep their original recipients, templates and command
        # checks. Bind the encrypted job to the approval and staff versions,
        # then re-evaluate the same independent authority before sending.
        "internal/http/approval_requests.go": [
            (b'h.queueNotice(ctx, tx, view.RequesterID, "Approval update", "Approval "+view.ID.String()+" is "+string(view.State)+".", false)',
             b'h.queueApprovalNotice(ctx, tx, view, view.RequesterID, "Approval update", "Approval "+view.ID.String()+" is "+string(view.State)+".")'),
            (b'h.queueNotice(ctx, tx, member.AccountID, "Approval required", "A scoped approval request awaits your decision: "+view.ID.String()+".", false)',
             b'h.queueApprovalNotice(ctx, tx, view, member.AccountID, "Approval required", "A scoped approval request awaits your decision: "+view.ID.String()+".")'),
            (sig := b"func (h *Handler) decisionAuthorities(ctx context.Context, tx pgx.Tx, t tenant, target workforce.Target, v approvals.View) ([]ids.ID, error) {",
             sig + b"\n\treturn decisionAuthoritiesAt(ctx, tx, t, target, v, h.Auth.Service.Now)\n}\n\nfunc decisionAuthoritiesAt(ctx context.Context, tx pgx.Tx, t tenant, target workforce.Target, v approvals.View, now func() time.Time) ([]ids.ID, error) {"),
            (b"Capability: cap, Now: h.Auth.Service.Now().UTC(), MFAAt: t.MFAAt", b"Capability: cap, Now: now().UTC(), MFAAt: t.MFAAt"),
        ],
        "internal/workers/notifications.go": [
            (before := b"\t// A broker envelope is not a signed user delegation.",
             b"\tif stop, err := w.suppressApproval(ctx, event, request); stop || err != nil {\n\t\treturn err\n\t}\n" + before),
        ],
        "internal/auth/http.go": [
            (b"serviceauth.Authenticate(gateway,", b"AuthenticateService(gateway,"),
            (b'raw := r.Header.Get("Authorization")',
             b'if h.canonicalActor(w, r, next) {\n\t\t\treturn\n\t\t}\n\t\traw := r.Header.Get("Authorization")'),
        ],
        # Canonical Professional readbacks require the exact requesting
        # appointment before a corporate document authorization can pass.
        "internal/http/operational_domains_hooks.go": [
            (b'rec, e := opsGet[OpsRecord](r.Context(), h.Auth.Service.Pool, "data_room_grants", p.Delegation.OrganizationID, id)',
             b'if h.professionalAppointmentGrant(w, r, p, id) {\n\t\treturn\n\t}\n\trec, e := opsGet[OpsRecord](r.Context(), h.Auth.Service.Pool, "data_room_grants", p.Delegation.OrganizationID, id)'),
        ],
        # Canonical graph requests are property-rooted and recheck all
        # visible links. The original handler remains the network default.
        "internal/http/inventory.go": [
            (sig := b"func (h *Handler) inventory" + name + b"(w http.ResponseWriter, r *http.Request) {",
             sig + b"\n\tif h.canonicalInventoryGraph(w, r, " + mode + b") {\n\t\treturn\n\t}")
            for name, mode in ((b"Hierarchy", b"false"), (b"Summary", b"true"))
        ],
        "internal/http/commercial_channel_intake.go": [
            (b'"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/distribution"',
             b'"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/auth"\n\t"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/distribution"'),
            (b"serviceauth.Authenticate(verifier,", b"auth.AuthenticateService(verifier,"),
        ],
    }
    for old, new in hooks.get(name, []):
        if data.count(old) != 1:
            raise ValueError("review origin integration hook: " + name)
        data = data.replace(old, new)
    if name == "internal/integrations/cfmeet/client_test.go":
        # The module moved down two directories. Keep the same pinned fixture.
        old = b'filepath.Join("..", "..", "..", "..", "..", "contracts",'
        if data.count(old) != 1:
            raise ValueError("review the CF Meet fixture path")
        data = data.replace(old, old.replace(b'"contracts",', b'"..", "..", "contracts",'))
    return data


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--seed", action="store_true")
    args = parser.parse_args()
    root = HERE.parents[3]
    if HERE.relative_to(root).as_posix() != NEW:
        raise ValueError("wrong destination")
    rows = subprocess.check_output(["git", "ls-tree", "-r", "-z", SOURCE, OLD + "/internal", OLD + "/migrations"], cwd=root)
    files = {}
    for row in rows.split(b"\0"):
        if not row:
            continue
        meta, name = row.decode().split("\t", 1)
        name = name.removeprefix(OLD + "/")
        if name.endswith(".gitkeep"):
            continue
        mode, kind, oid = meta.split()
        if mode not in ("100644", "100755") or kind != "blob" or not name.endswith((".go", ".sql")):
            raise ValueError(name)
        files[name] = oid
    if sum(f.endswith(".sql") for f in files) != 58 or sum(f.endswith(".go") for f in files) != 300:
        raise ValueError("unexpected source inventory")
    with subprocess.Popen(["git", "cat-file", "--batch"], cwd=root, stdin=subprocess.PIPE, stdout=subprocess.PIPE) as git:
        for name, oid in files.items():
            dest = HERE / name
            if name in COMPOSITION:
                if not args.seed and not dest.is_file():
                    raise ValueError("missing composition file: " + name)
                continue
            git.stdin.write((oid + "\n").encode())
            git.stdin.flush()
            _, kind, size = git.stdout.readline().split()
            raw = git.stdout.read(int(size))
            if kind != b"blob" or git.stdout.read(1) != b"\n":
                raise ValueError("invalid Git object: " + name)
            expected = adapt(name, raw)
            if args.seed and not dest.exists():
                dest.parent.mkdir(exist_ok=True, parents=True)
                with dest.open("xb") as f:
                    f.write(expected)
            if not dest.is_file() or dest.read_bytes().replace(b"\r\n", b"\n") != expected.replace(b"\r\n", b"\n"):
                raise ValueError("review origin divergence: " + name)
        git.stdin.close()
        if git.wait():
            raise ValueError("could not load baseline")
    runpy.run_path(str(HERE.parent / "verify_provider_tests.py"))["verify"]("business", args.seed)
    print(SOURCE, len(files) - len(COMPOSITION), "ported files including",
          sum(f.endswith("_test.go") for f in files), "test files and 58 migrations")


if __name__ == "__main__":
    main()
