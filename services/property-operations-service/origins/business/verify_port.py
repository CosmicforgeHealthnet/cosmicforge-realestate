#!/usr/bin/env python3
"""Check migrated Business code at the recorded source SHA. No remote access.

--seed creates missing copies only and refuses to replace diverged code.
The three composition files below intentionally use the shared service pool.
"""
import argparse
import json
import re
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
        # Optional independently certified development link on Business acceptance only.
        "internal/http/project_handover.go": [
            (b"var p businessProject",
             b"var p businessProject\n\tvar link *DevelopmentMilestone"),
            (b"_, _, err = h.authorize(ctx, tx, \"projects:read\", \"PROPERTY\", p.Grant.Property, false)\n\t\treturn err",
             b"_, _, err = h.authorize(ctx, tx, \"projects:read\", \"PROPERTY\", p.Grant.Property, false)\n\t\tif err != nil || p.Receipt == nil {\n\t\t\treturn err\n\t\t}\n\t\tif err = tx.QueryRow(ctx, `SELECT handover->'development_milestone' FROM business_project_authorizations WHERE id=$1 AND organisation_id=$2`, id, t.Organisation).Scan(&link); err != nil || link == nil {\n\t\t\treturn err\n\t\t}\n\t\t_, _, err = h.authorize(ctx, tx, \"projects:read\", \"DEVELOPMENT\", link.Development, false)\n\t\treturn err"),
            (b"reply(w, r, 200, p.Receipt, nil)",
             b"reply(w, r, 200, BusinessHandoverReceipt{ProjectReceipt: *p.Receipt, Development: link}, nil)"),
            (b"var in ProjectAuthorityDecision",
             b"var in BusinessHandoverDecision"),
            (b"\t// Match the source commitment",
             b"\tif in.Development != nil {\n\t\tif !in.Development.valid() {\n\t\t\treply(w, r, 0, nil, projectConflict())\n\t\t\treturn\n\t\t}\n\t\t// Check both scopes before any idempotent response can be replayed.\n\t\tif _, _, e = h.authorize(r.Context(), h.Auth.Service.Pool, \"projects:write\", \"DEVELOPMENT\", in.Development.Development, true); e != nil {\n\t\t\treply(w, r, 0, nil, e)\n\t\t\treturn\n\t\t}\n\t}\n\t// Match the source commitment"),
            (b"\treceipt := snapshot.Receipt",
             b"\tif in.Development != nil {\n\t\tif _, _, e = h.authorize(r.Context(), h.Auth.Service.Pool, \"projects:write\", \"PROPERTY\", snapshot.Grant.Property, true); e != nil {\n\t\t\treply(w, r, 0, nil, e)\n\t\t\treturn\n\t\t}\n\t}\n\treceipt := snapshot.Receipt"),
            (b"\t\tif e = h.requireCommercialApproval",
             b"\t\tif in.Development != nil {\n\t\t\tif e = h.bindMilestone(ctx, tx, t, g, *in.Development); e != nil {\n\t\t\t\treturn 0, nil, e\n\t\t\t}\n\t\t\toperation[\"development_milestone\"] = *in.Development\n\t\t}\n\t\tif e = h.requireCommercialApproval"),
            (b"\t\ttag, e := tx.Exec",
             b"\t\tstored := BusinessHandoverReceipt{ProjectReceipt: *receipt, Development: in.Development}\n\t\ttag, e := tx.Exec"),
            (b"`, id, receipt, now, t.Account, in.Approval)",
             b"`, id, stored, now, t.Account, in.Approval)"),
            (b"return 200, receipt, h.projectEvent",
             b"return 200, stored, h.projectEvent"),
        ],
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


def verify_handover_contract(root, write):
    """Retain the Business request and receipt, extending only acceptance."""
    original = json.loads((root / "contracts/public/openapi/business-operations.yaml").read_text(encoding="utf-8"))
    route = "/api/v1/business/project-authorizations/{id}/handover"
    request = original["paths"][route]["post"]["requestBody"]["content"]["application/json"]["schema"]
    if request != {"$ref": "#/components/schemas/ProjectAuthorityDecision"}:
        raise ValueError("review Business project handover operation")
    schemas = original["components"]["schemas"]
    decision = schemas["ProjectAuthorityDecision"]
    receipt = schemas["ProjectReceipt"]
    fields = {}
    for kind in ("development", "milestone", "certification"):
        fields[kind + "_id"] = decision["properties"]["approval_id"]
        fields[kind + "_version"] = dict(decision["properties"]["version"], minimum=1)
    definitions = {"DevelopmentMilestone": {"type": "object", "additionalProperties": False,
                   "properties": fields, "required": list(fields)}, "ProjectReceipt": receipt}
    for model in (decision, receipt):
        if "development_milestone" in model["properties"]:
            raise ValueError("Business source now declares a development milestone")
        model["properties"]["development_milestone"] = {"$ref": "#/$defs/DevelopmentMilestone"}
    decision.update({"$schema": "https://json-schema.org/draft/2020-12/schema",
                     "title": "Property Operations Business project handover decision",
                     "$comment": "Retained POST " + route + ". Response data and accepted GET use #/$defs/ProjectReceipt. "
                     "Linking requires projects:write on the property and development plus an independent expense "
                     "approval bound to this exact milestone, report, budget and total. No payment release.",
                     "$defs": definitions})
    # Resolve only the source receipt's transitive types in the standalone file.
    while refs := set(re.findall(r"#/components/schemas/(\w+)", json.dumps(decision))) - definitions.keys():
        definitions.update((name, schemas[name]) for name in refs)
    content = json.dumps(decision, indent=2, sort_keys=True).replace("#/components/schemas/", "#/$defs/") + "\n"
    dest = root / "contracts/schemas/property-operations-business-handover.schema.json"
    if write:
        dest.write_text(content, encoding="utf-8", newline="\n")
    if dest.read_text(encoding="utf-8") != content:
        raise ValueError("review candidate handover schema and regenerate with --write-handover-schema")


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--seed", action="store_true")
    parser.add_argument("--write-handover-schema", action="store_true")
    args = parser.parse_args()
    root = HERE.parents[3]
    if HERE.relative_to(root).as_posix() != NEW:
        raise ValueError("wrong destination")
    verify_handover_contract(root, args.write_handover_schema)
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
