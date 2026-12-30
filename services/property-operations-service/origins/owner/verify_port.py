"""Check the retained Owner source and migrations against the staging baseline."""
import io
from pathlib import Path
import runpy
import subprocess
import tarfile

PIN = "12ede77a2df4c784309bd038a1b513e91fbe387f"
SOURCE = "services/individual-owner-service/"
TARGET = "services/property-operations-service/origins/owner/"
MODULE = "github.com/CosmicforgeHealthnet/cosmicforge-realestate/"
HERE = Path(__file__).resolve().parent
REPO = HERE.parents[3]

# These are the only retained files with composition changes.
COMPOSITION = {
    "internal/app/app.go",
    "internal/app/worker_health.go",
    "internal/apidoc/apidoc_test.go",
    "internal/http/router.go",
    "internal/usecases/login.go",
}
ADDITIONS = {"internal/usecases/managed_stays_test.go", "owner.go", "handover.go", "recovery.go", "sign_in.go", "internal/usecases/managed_session.go", "tests/propertyfixture/view.go", "internal/http/routes_project_payments.go", "internal/usecases/project_payments.go",
             "internal/apidoc/project_payment_contract_test.go", "internal/apidoc/shortlet_contract_test.go", "internal/http/canonical.go", "internal/usecases/owner_report.go", "internal/usecases/owner_report_test.go",
             "internal/http/routes_passport.go", "internal/usecases/passport.go",
             "internal/http/professional_client.go", "internal/usecases/professional_client.go"}


IDENTITY = runpy.run_path(str(HERE.parent / "one_identity.py"))
REWRITTEN, REMOVED, ADDED = (IDENTITY[k]["owner"] for k in ("REWRITTEN", "REMOVED", "ADDED"))


def normalize(data):
    return data.replace(b"\r\n", b"\n")


def main():
    archive = subprocess.check_output(
        ["git", "-c", "core.autocrlf=false", "archive", PIN, SOURCE + "internal", SOURCE + "migrations"],
        cwd=REPO,
    )
    covered = set()
    manager = runpy.run_path(str(HERE.parent / "owner_manager_changes.py"))["apply"]
    passport = runpy.run_path(str(HERE.parent / "passport_hooks.py"))["apply"]
    with tarfile.open(fileobj=io.BytesIO(archive)) as files:
        for record in files:
            if not record.isfile() or not record.name.endswith((".go", ".sql")):
                continue
            path = record.name.removeprefix(SOURCE)
            original = normalize(files.extractfile(record).read())
            expected = original.replace((MODULE + SOURCE).encode(), (MODULE + TARGET).encode()) if path.endswith(".go") else original
            if path == "internal/http/routes_property.go":
                marker = b"supplyRoutes(), projectRoutes(), maintenanceRoutes()"
                if expected.count(marker) != 1:
                    raise SystemExit("Review the Owner project payment route hook")
                expected = expected.replace(marker, b"supplyRoutes(), projectRoutes(), projectPaymentRoutes(), maintenanceRoutes()")
            if path == "internal/apidoc/handoff_test.go":
                expected = expected.replace(b"../../../../", b"../../../../../../")
            if path in {"internal/usecases/manager_commands.go", "internal/usecases/maintenance.go"}:
                # The assignment ID never changes. Continue serializing spend and approvals
                # while allowing the denial receipt's FK check on another connection.
                lock = b"SELECT id FROM manager_assignments WHERE id=$1 FOR UPDATE"
                if expected.count(lock) != 1:
                    raise SystemExit("Review the assignment lock in " + path)
                expected = expected.replace(lock, lock.replace(b"FOR UPDATE", b"FOR NO KEY UPDATE"))
            if path == "internal/usecases/utilities.go":
                # PostgreSQL jsonb may change formatting. Keep category order and all amounts immutable.
                old = b'\t\tif b.Status != "DRAFT" && (string(jsonb(in.Categories)) != string(b.Categories) || total != b.TotalExpectedMinor ||'
                if expected.count(old) != 1:
                    raise SystemExit("Review the Owner budget closure comparison")
                expected = expected.replace(old, (
                    b'\t\tvar storedCategories []BudgetCategory\n'
                    b'\t\tif b.Status != "DRAFT" {\n'
                    b'\t\t\tif err := json.Unmarshal(b.Categories, &storedCategories); err != nil {\n'
                    b'\t\t\t\treturn err\n'
                    b'\t\t\t}\n'
                    b'\t\t}\n'
                    b'\t\tif b.Status != "DRAFT" && (!slices.Equal(in.Categories, storedCategories) || total != b.TotalExpectedMinor ||'
                ))
            if path == "internal/usecases/agreements.go":
                # Provider preflight checks the same write capability without
                # taking a transaction lock. Mutations still lock after authorization.
                signature = (
                    b"(ctx context.Context, subj authz.Subject, id ids.ID, action authz.Action) "
                    b"(db.Agreement, authz.Decision, error) {\n"
                )
                marker = b"func (s *Service) agreementFor" + signature
                lock = (
                    b"\tif err == nil && action != authz.Read(authz.CapAgreementsManage) {\n"
                    b"\t\ta, err = s.q.GetAgreementForUpdate(ctx, mustTx(ctx), id)\n"
                    b"\t}\n"
                )
                preflight = (
                    b"\ta, _, err := s.agreementFor(ctx, subj, id, authz.Do(authz.CapAgreementsManage))\n"
                    b'\tif err != nil || a.Status != "SIGNING" || a.EsignEnvelopeRef == nil || s.ESign == nil {'
                )
                if any(expected.count(part) != 1 for part in (marker, lock, preflight)):
                    raise SystemExit("Review the Owner agreement cancellation preflight")
                helper = (
                    b"\ta, d, err := s.authorizedAgreement(ctx, subj, id, action)\n" + lock +
                    b"\treturn a, d, err\n}\n\n"
                    b"// authorizedAgreement checks the requested capability without acquiring a write\n"
                    b"// lock. Provider preflight runs outside a transaction. The command repeats the\n"
                    b"// authorization and locks the current row through agreementFor before writing.\n"
                    b"func (s *Service) authorizedAgreement" + signature
                )
                expected = expected.replace(lock, b"").replace(marker, marker + helper)
                expected = expected.replace(preflight, preflight.replace(b"s.agreementFor(", b"s.authorizedAgreement("))
            if path == "internal/usecases/sale.go":
                marker = b"\treturn s.q.InsertDueDiligenceItem(ctx, mustTx(ctx), db.InsertDueDiligenceItemParams{"
                guard = (
                    b"\tif in.ProfessionalAppointmentRef != nil {\n"
                    b"\t\ta, err := s.q.GetAppointment(ctx, mustTx(ctx), *in.ProfessionalAppointmentRef)\n"
                    b"\t\tif isNoRows(err) || (err == nil && ((a.SaleID != nil && *a.SaleID != t.ID) || (a.PropertyID != nil && *a.PropertyID != t.PropertyID))) {\n"
                    b'\t\t\treturn db.DueDiligenceItem{}, apperrors.InvalidRequest("The appointment does not match this sale or its property.")\n'
                    b"\t\t}\n"
                    b"\t\tif err != nil {\n"
                    b"\t\t\treturn db.DueDiligenceItem{}, err\n"
                    b"\t\t}\n"
                    b"\t}\n"
                )
                if expected.count(marker) != 1:
                    raise SystemExit("Review the Owner sale appointment guard")
                expected = expected.replace(marker, guard + marker)
            if path == "internal/usecases/professionals.go":
                marker = b"WHERE d.id = $1`, in.TargetID).Scan(&owner)"
                target = (
                    b"WHERE d.id = $1\n"
                    b"                AND ($2::uuid IS NULL OR d.sale_id = $2)\n"
                    b"                AND (d.professional_appointment_ref IS NULL OR d.professional_appointment_ref = $3)`, in.TargetID, a.SaleID, id).Scan(&owner)"
                )
                if expected.count(marker) != 1:
                    raise SystemExit("Review the Owner due diligence finding scope")
                expected = expected.replace(marker, target)
            if path == "internal/usecases/applications.go":
                # Bind the optional lead to the same signed customer and listing as a viewing.
                marker = b"\t\tvar policyID *ids.ID\n\t\tif p, err := s.q.LatestScreeningPolicy(ctx, tx, l.PropertyID); err == nil {"
                guard = (
                    b"\t\tif in.InquiryID != nil {\n"
                    b"\t\t\ti, err := s.q.GetInquiry(ctx, tx, *in.InquiryID)\n"
                    b"\t\t\tif isNoRows(err) || (err == nil && (i.ListingID != l.ID || i.CustomerRefID != customer)) {\n"
                    b'\t\t\t\treturn precondition("INQUIRY_INVALID", "The inquiry does not belong to this customer and listing.")\n'
                    b"\t\t\t}\n"
                    b"\t\t\tif err != nil {\n"
                    b"\t\t\t\treturn err\n"
                    b"\t\t\t}\n"
                    b"\t\t}\n"
                )
                if expected.count(marker) != 1:
                    raise SystemExit("Review the Owner application inquiry guard")
                expected = expected.replace(marker, guard + marker)
            if path == "internal/usecases/shortlet.go":
                # POJ-22 adds one optional object, checks both historical external
                # reference replays and new bookings before writing a reservation.
                additions = (
                    (b'\n}\n\n// GuestView is a guest of a booking.',
                     b'\n\tExpectedPrice   *struct {\n'
                     b'\t\tPricingVersionID ids.ID `json:"pricing_version_id" v:"required"`\n'
                     b'\t\tCurrency         string `json:"currency" v:"required,format=currency"`\n'
                     b'\t\tTotalMinor       int64  `json:"total_minor" v:"required,min=1"`\n'
                     b'\t} `json:"expected_price,omitempty" doc:"Accept only this pricing version and upfront total for the requested dates."`\n'
                     b'}\n\nfunc (in CustomerBookingInput) checkPrice(version ids.ID, currency string, total int64) error {\n'
                     b'\tif price := in.ExpectedPrice; price != nil && (price.PricingVersionID != version || price.Currency != currency || price.TotalMinor != total) {\n'
                     b'\t\treturn conflict("STAY_PRICE_CHANGED", "Refresh the price for these dates before booking.")\n'
                     b'\t}\n\treturn nil'),
                    (b'\t\t\t\tout, err = s.bookingView(ctx, b)\n\t\t\t\treturn err\n\t\t\t} else if !isNoRows(err) {',
                     b'\t\t\t\tif err := in.checkPrice(b.PricingVersionID, b.Currency, b.TotalMinor); err != nil {\n'
                     b'\t\t\t\t\treturn err\n\t\t\t\t}\n'),
                    (b'\t\tlp, err := s.legalPolicy(ctx, l.PropertyID)\n\t\tif err != nil {\n\t\t\treturn err\n\t\t}\n\t\tpaymentHold, approvalTTL :=',
                     b'\t\tif err := in.checkPrice(cost.PricingVersionID, cost.Cost.Currency, cost.Cost.UpfrontTotal); err != nil {\n'
                     b'\t\t\treturn err\n\t\t}\n'),
                )
                for marker, insertion in additions:
                    if expected.count(marker) != 1:
                        raise SystemExit("Review the Owner personal booking price guard")
                    expected = expected.replace(marker, insertion + marker)
            if path == "internal/usecases/consumers.go":
                # Only the professional event precheck may use the signed report metadata read.
                original_check = b'return s.CheckProviderEvidence(ctx, actor(p.ProfessionalRef), p.MediaRefs(), "DOCUMENT", "IMAGE")'
                if expected.count(original_check) != 1:
                    raise SystemExit("Review the Owner professional evidence consumer")
                expected = expected.replace(original_check, b'return s.professionalReportEvidence(ctx, actor(p.ProfessionalRef), e, p)')
            if path == "internal/usecases/availability.go":
                # A listing that comes back online needs the same identity and
                # records the same proof as one that is published.
                for old, changed in (
                    (b'\t"context"\n', b'\t"context"\n\t"errors"\n'),
                    (b"\t\t\tif problems, err := s.readiness(ctx, l); err != nil {\n\t\t\t\treturn err\n\t\t\t} else if len(problems) == 0 {\n",
                     b"\t\t\tproblems, err := s.readiness(ctx, l)\n\t\t\tif err != nil {\n\t\t\t\treturn err\n\t\t\t}\n"
                     b"\t\t\t// The same owner's identity that publishing needs. Without it the\n"
                     b"\t\t\t// confirmation counts and the listing stays paused.\n"
                     b"\t\t\tidentity := s.requireIdentity(ctx, s.actingAccount(ctx, subj, l.PropertyID), GateListingPublish)\n"
                     b"\t\t\tvar refused *apperrors.Error\n"
                     b"\t\t\tif identity != nil && !errors.As(identity, &refused) {\n\t\t\t\treturn identity\n\t\t\t}\n"
                     b"\t\t\tif len(problems) == 0 && identity == nil {\n"
                     b"\t\t\t\tif err := s.recordProof(ctx, l, false); err != nil {\n\t\t\t\t\treturn err\n\t\t\t\t}\n"),
                ):
                    if expected.count(old) != 1:
                        raise SystemExit("Review the Owner availability confirmation")
                    expected = expected.replace(old, changed)
            if path == "internal/usecases/catalog.go":
                # verification-service also announces linked accounts; this
                # consumer takes the results of checks only.
                filters = b'Filters: []string{prefix + ".verification.>"}'
                if expected.count(filters) != 1:
                    raise SystemExit("Review the Owner verification subscription")
                expected = expected.replace(filters, b"Filters: verificationSubjects(prefix)")
            if path == "internal/usecases/verification.go":
                # Both reads in SyncMyVerification must see the command transaction.
                # A pool read after reconciliation returns the previous decision.
                read = b"s.q.GetVerificationLink(ctx, s.Pool, verificationID)"
                if expected.count(read) != 2:
                    raise SystemExit("Review the Owner verification projection reads")
                expected = expected.replace(read, read.replace(b"s.Pool", b"s.dbq(ctx)"))
            for name, proof, id_ in (("internal/usecases/ownership.go", b"Ownership parties changed", b"propertyID"),
                                     ("internal/usecases/property.go", b"Address changed", b"id")):
                # Proof that ends because the owner changed what was proven takes
                # the listings down like proof that expires.
                if path == name:
                    head, found, tail = expected.partition(proof)
                    body, end, rest = tail.partition(b"return err\n")
                    brace, close, rest = rest.partition(b"}\n")
                    if not found or not end or brace.strip():
                        raise SystemExit("Review the Owner loss of authority")
                    expected = (head + found + body + end + brace + close + brace + b"if err := s.authorityLost(ctx, " + id_
                                + b", \"REVERIFICATION_REQUIRED\"); err != nil {\n" + brace + b"\treturn err\n" + brace + b"}\n" + rest)
            if path in REMOVED:
                continue
            expected = manager(path, passport("owner", path, expected))
            current = normalize((HERE / path).read_bytes())
            if path not in COMPOSITION | REWRITTEN and current != expected:
                raise SystemExit(f"Unreviewed source change at {path}")
            covered.add(path)
    actual = {
        file.relative_to(HERE).as_posix()
        for file in HERE.rglob("*")
        if file.suffix in {".go", ".sql"} and file.is_file()
    }
    provider = runpy.run_path(str(HERE.parent / "verify_provider_tests.py"))["verify"]("owner")
    if actual != covered | ADDITIONS | ADDED | provider:
        raise SystemExit("Owner origin file inventory differs from the pinned source port")
    if len(covered) != 232 or sum(path.endswith(".sql") for path in covered) != 41:
        raise SystemExit("Owner origin source or migration coverage changed")
    print(f"{PIN} {len(covered)} ported files including 41 migrations and all source test files")


if __name__ == "__main__":
    main()
