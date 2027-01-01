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
PASSPORT = runpy.run_path(str(HERE.parent / "passport_hooks.py"))["apply"]
IDENTITY = runpy.run_path(str(HERE.parent / "one_identity.py"))
REWRITTEN, REMOVED, ADDED = (IDENTITY[k]["business"] for k in ("REWRITTEN", "REMOVED", "ADDED"))
COMPOSITION = {"internal/app/app.go", "internal/config/config.go", "internal/config/database.go"}


def adapt(name, data):
    if name.endswith(".go"):
        data = data.replace(PREFIX + OLD.encode() + b"/", PREFIX + NEW.encode() + b"/")
    # Origin-only middleware. Existing network requests still use the
    # original verifier. Only ServeCanonical/ServeInternal can bind requests.
    hooks = {
        "internal/http/organisation.go": [
            (b"\t\th.registerHierarchy(r)", b"\t\th.registerProjectPayments(r)\n\t\th.registerHierarchy(r)"),
        ],
        "internal/http/commercial_partner_contracts.go": [
            (b"func (h *Handler) registerPartnerRoutes(r chi.Router) {",
             b'func (h *Handler) registerPartnerRoutes(r chi.Router) {\n'
             b'\tr.With(serviceauth.RequireCaller(platform.ArtisanService, platform.PaymentService)).\n'
             b'\t\tGet("/project-authorizations/{id}/charges/{charge}", h.internalProjectCharge)'),
        ],
        # Optional Business-initiated company review. No Admin enforcement.
        "internal/app/identity.go": [
            (b"\tdomain.CapacityAuthority = verify",
             b"\tdomain.CapacityAuthority = verify\n\tif endpoint := loader.String(\"ADMIN_SERVICE_URL\", \"\"); endpoint != \"\" {\n\t\tclient, e := httpx.NewClient(httpx.ClientConfig{BaseURL: endpoint, Tokens: identity.Signer, Audience: string(platform.AdminService), Timeout: 8 * time.Second})\n\t\tif e != nil {\n\t\t\treturn e\n\t\t}\n\t\tdomain.CompanyReviews = client\n\t}"),
            (b'\t"time"\n)', b'\t"net/http"\n\t"time"\n)'),
            (b"\ta.Router = NewRouter(a.Health,",
             b"\ta.Professionals = func(prefix string) http.Handler { return domain.ProfessionalRouter(identity.Verifier, prefix) }\n\ta.Accounts = service\n\ta.Router = NewRouter(a.Health,"),
        ],
        "internal/integrations/verification/client.go": [
            (b'type Case struct {\n',
             b'type Case struct {\n\tRequestedByService string `json:"requested_by_service"`\n\tOrganizationID     ids.ID `json:"organization_id"`\n\n'),
        ],
        "internal/http/lifecycle.go": [
            (b'\tr.Post("/organisation/representative", h.changeRepresentative)',
             b'\tr.Post("/organisation/representative-verification", h.verifyRepresentative)\n\tr.Post("/organisation/representative", h.changeRepresentative)'),
            (b'\tif h.RepresentativeAuthority == nil {\n\t\treply(w, r, 0, nil, apperrors.Unavailable("Verification Service does not yet expose legal representative authority assertions."))\n\t\treturn\n\t}\n\tassertion, err := h.RepresentativeAuthority.Representative(r.Context(), t.Organisation, in.Account, in.Verification)\n\tif err != nil {\n\t\treply(w, r, 0, nil, apperrors.Unavailable("Representative authority is unavailable."))\n\t\treturn\n\t}\n\tif !assertion.Verified || assertion.OrganisationID != t.Organisation || assertion.AccountID != in.Account || assertion.CaseID != in.Verification || !h.Auth.Service.Now().Before(assertion.ExpiresAt) {\n\t\treply(w, r, 0, nil, apperrors.PermissionDenied("Current representative authority required."))\n\t\treturn\n\t}\n',
             b'\tif t.Account != t.Representative || in.Account == t.Account || in.ApprovalID.ValidateV7() != nil {\n\t\treply(w, r, 0, nil, representativeDenied())\n\t\treturn\n\t}\n\tkyb, expiry, err := h.representativeProof(r.Context(), t, in.Account, in.Verification)\n\tif err != nil {\n\t\treply(w, r, 0, nil, err)\n\t\treturn\n\t}\n'),
            (b'\t\tvar active bool\n\t\tif err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM staff_memberships m JOIN business_accounts a ON a.id=m.account_id WHERE m.organisation_id=$1 AND m.account_id=$2 AND m.status=\'ACTIVE\' AND a.status=\'ACTIVE\' AND m.effective_at<=now() AND (m.expires_at IS NULL OR m.expires_at>now()))`, t.Organisation, in.Account).Scan(&active); err != nil {\n\t\t\treturn 0, nil, err\n\t\t}\n\t\tif !active {\n\t\t\treturn 0, nil, apperrors.PermissionDenied("The successor must have an active membership.")\n\t\t}\n',
             b'\t\tif err = h.lockRepresentative(ctx, tx, t, in.Account, kyb, expiry); err != nil {\n\t\t\treturn 0, nil, err\n\t\t}\n'),
            (b"\tr.Post(\"/organisation/lifecycle\", h.changeLifecycle)",
             b"\tr.Post(\"/organisation/lifecycle\", h.changeLifecycle)\n\tr.Post(\"/organisation/lifecycle/reviews\", h.requestCompanyReview)"),
            (b"\tvar in struct {\n\t\tState      organisation.State `json:\"state\"`\n\t\tVersion    int64              `json:\"version\"`\n\t\tReason     string             `json:\"reason\"`\n\t\tApprovalID ids.ID             `json:\"approval_id,omitempty\"`\n\t}",
             b"\tvar in lifecycleInput"),
            (b"\t// Resuming operations requires",
             b"\tvar sourceProof reviewSource\n\tif in.Review != nil {\n\t\tsourceProof, err = h.citedSuspension(r.Context(), t, in)\n\t\tif err != nil {\n\t\t\treply(w, r, 0, nil, err)\n\t\t\treturn\n\t\t}\n\t}\n\t// Resuming operations requires"),
            (b"\t\tif err = organisation.Transition",
             b"\t\tif in.Review != nil {\n\t\t\tif err = h.consumeCitedSuspension(ctx, tx, t, in, sourceProof); err != nil {\n\t\t\t\treturn 0, nil, err\n\t\t\t}\n\t\t}\n\t\tif err = organisation.Transition"),
        ],
        # verification-service also announces linked accounts; this consumer
        # takes the results of checks only.
        "internal/workers/runtime.go": [
            (b'FilterSubjects: []string{r.prefix + ".verification.>"}', b"FilterSubjects: verificationSubjects(r.prefix)"),
        ],
        "internal/http/tenant.go": [
            (b"\tProjects       *httpx.Client",
             b"\tProjects       *httpx.Client\n\tCompanyReviews *httpx.Client"),
        ],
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
            (b"\tdigest, err := operationDigest(in.Action, in.Operation)\n\treply(w, r, 200,",
             b"\tin.Operation, err = bindCompanyApproval(r.Context(), h.Auth.Service.Pool, t, in)\n\tif err != nil {\n\t\treply(w, r, 0, nil, err)\n\t\treturn\n\t}\n\tdigest, err := operationDigest(in.Action, in.Operation)\n\treply(w, r, 200,"),
            (b"\t\tdigest, err := operationDigest(in.Action, in.Operation)",
             b"\t\tin.Operation, err = bindCompanyApproval(ctx, tx, t, in)\n\t\tif err != nil {\n\t\t\treturn 0, nil, err\n\t\t}\n\t\tdigest, err := operationDigest(in.Action, in.Operation)"),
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
        # Where a stay is, and who offers it, for Marketplace search.
        "internal/http/commercial_content.go": [
            (b'\tMediaLinkIDs  []ids.ID `json:"media_link_ids"`\n}',
             b'\tMediaLinkIDs  []ids.ID `json:"media_link_ids"`\n\t// Place lets Marketplace find the offer by where and what it is.\n\tPlace *ListingPlace `json:"place,omitempty"`\n}'),
            (b"\t\tseen[id] = true\n\t}\n\treturn nil\n}\nfunc (c CommercialContent) quality()",
             b"\t\tseen[id] = true\n\t}\n\tif c.Place != nil {\n\t\treturn c.Place.validate()\n\t}\n\treturn nil\n}\nfunc (c CommercialContent) quality()"),
        ],
        "internal/http/commercial_maintenance.go": [
            (b'origins/business/internal/auth"\n',
             b'origins/business/internal/auth"\n\t"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/distribution"\n'),
            (b'\tbody["field_authority_versions"] = versions\n',
             b'\tbody["field_authority_versions"] = versions\n\tif c.ProviderCode == distribution.Marketplace {\n\t\treturn h.marketplacePresentation(ctx, q, c, listing, body)\n\t}\n'),
        ],
        "internal/http/commercial_channel_intake.go": [
            (b'"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/distribution"',
             b'"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/auth"\n\t"github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/property-operations-service/origins/business/internal/distribution"'),
            (b"serviceauth.Authenticate(verifier,", b"auth.AuthenticateService(verifier,"),
        ],
    }
    for old, new in hooks.get(name, []) + PLATFORM_HOLDS.get(name, []):
        if data.count(old) != 1:
            raise ValueError("review origin integration hook: " + name)
        data = data.replace(old, new)
    data = PASSPORT("business", name, data)
    if name == "internal/integrations/cfmeet/client_test.go":
        # The module moved down two directories. Keep the same pinned fixture.
        old = b'filepath.Join("..", "..", "..", "..", "..", "contracts",'
        if data.count(old) != 1:
            raise ValueError("review the CF Meet fixture path")
        data = data.replace(old, old.replace(b'"contracts",', b'"..", "..", "contracts",'))
    return data


# Platform administration can hold a company or a listing; the company cannot
# lift the hold or publish through it (migration 00060).
PLATFORM_HOLDS = {
    "internal/http/commercial_partner_contracts.go": [
        (b"func (h *Handler) registerPartnerRoutes(r chi.Router) {\n",
         b"func (h *Handler) registerPartnerRoutes(r chi.Router) {\n\tr.Group(h.registerPlatformRoutes)\n"),
    ],
    "internal/http/commercial_content.go": [
        (b"payload map[string]any) (any, error) {\n\tid := ids.New()\n",
         b"payload map[string]any) (any, error) {\n\tif state == \"PUBLISHED\" {\n\t\tif e := notHeld(ctx, tx, t.Organisation, l.ID); e != nil {\n"
         b"\t\t\treturn nil, e\n\t\t}\n\t}\n\tid := ids.New()\n"),
    ],
    "internal/http/lifecycle.go": [
        (b"\t\tvar version int64\n\t\tif err = tx.QueryRow(ctx, `SELECT state,version FROM organisations WHERE id=$1 FOR UPDATE`, "
         b"t.Organisation).Scan(&state, &version); err != nil {\n\t\t\treturn 0, nil, err\n\t\t}\n",
         b"\t\tvar version int64\n\t\tvar hold string\n\t\tif err = tx.QueryRow(ctx, `SELECT state,version,platform_hold FROM organisations WHERE id=$1 FOR UPDATE`, "
         b"t.Organisation).Scan(&state, &version, &hold); err != nil {\n\t\t\treturn 0, nil, err\n\t\t}\n"
         b"\t\tif err := heldRefuses(hold, in.State); err != nil {\n\t\t\treturn 0, nil, err\n\t\t}\n"),
        (b"\tvar sourceProof reviewSource\n\tif in.Review != nil {",
         b"\t// A held company learns so without asking the provider; the command checks\n"
         b"\t// the hold again on the locked row.\n\tvar hold string\n"
         b"\tif err := h.Auth.Service.Pool.QueryRow(r.Context(), `SELECT platform_hold FROM organisations WHERE id=$1`, t.Organisation).Scan(&hold); err != nil {\n"
         b"\t\treply(w, r, 0, nil, err)\n\t\treturn\n\t}\n"
         b"\tif err := heldRefuses(hold, in.State); err != nil {\n\t\treply(w, r, 0, nil, err)\n\t\treturn\n\t}\n"
         b"\tvar sourceProof reviewSource\n\tif in.Review != nil {"),
    ],
}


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
            if name in REMOVED:
                if dest.exists():
                    raise ValueError("removed credential file returned: " + name)
                continue
            if name in COMPOSITION | REWRITTEN:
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
            if name == "internal/http/commercial_manager_commands.go":
                # bec45569 expires pending and approved authority before it can be consumed.
                for old, new in (
                    (b'case v.State != "APPROVED":', b'case v.State != "APPROVED" || !v.ExpiresAt.After(h.Auth.Service.Now()):'),
                    (b"CASE WHEN state='PENDING' AND expires_at<=now()", b"CASE WHEN state IN ('PENDING','APPROVED') AND expires_at<=now()"),
                ):
                    if expected.count(old) != 1:
                        raise ValueError("review the business manager approval expiry check")
                    expected = expected.replace(old, new)
            if name in {
                "internal/http/operational_domains_hooks.go",
                "internal/http/inventory_changes.go",
                "internal/http/commercial_manager_records.go",
                "internal/http/commercial_manager_commands.go",
                "internal/http/commercial_manager_letting.go",
                "tests/integration/market_desk_test.go",
            }:
                manager = runpy.run_path(str(HERE.parent / "owner_manager_changes.py"))
                expected = manager["apply"](name, expected, "business")
            if args.seed and not dest.exists():
                dest.parent.mkdir(exist_ok=True, parents=True)
                with dest.open("xb") as f:
                    f.write(expected)
            if not dest.is_file() or dest.read_bytes().replace(b"\r\n", b"\n") != expected.replace(b"\r\n", b"\n"):
                raise ValueError("review origin divergence: " + name)
        for name in ADDED:
            if not (HERE / name).is_file():
                raise ValueError("missing identity file: " + name)
        git.stdin.close()
        if git.wait():
            raise ValueError("could not load baseline")
    runpy.run_path(str(HERE.parent / "verify_provider_tests.py"))["verify"]("business", args.seed)
    print(SOURCE, len(files) - len(COMPOSITION | REWRITTEN | REMOVED), "ported files including",
          sum(f.endswith("_test.go") for f in files), "test files and 58 migrations")


if __name__ == "__main__":
    main()
