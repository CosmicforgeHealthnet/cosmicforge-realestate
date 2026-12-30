"""Verify retained Provider tests against the pre-consolidation source.

Read source via git archive to avoid copying an unreviewed working directory.
--seed creates absent files only and never overwrites a divergent fixture.
"""
import argparse
import io
import json
from pathlib import Path
import re
import runpy
import subprocess
import tarfile

PIN = "12ede77a2df4c784309bd038a1b513e91fbe387f"
HERE = Path(__file__).resolve().parent
REPO = HERE.parents[2]
PREFIX = "github.com/CosmicforgeHealthnet/cosmicforge-realestate/services/"
REWRITTEN = runpy.run_path(str(HERE / "one_identity.py"))["REWRITTEN"]
HOST = PREFIX + "property-operations-service/"
ORIGINS = {"owner": "individual-owner-service", "business": "business-operations-service"}
MATRIX = "docs/implementation/vendor-artisan-requirements-matrix.json"


# Exact named acceptance tests ported alongside the matrix-selected helpers.
# These names come only from the reviewed origin file at PIN.
JOURNEY_TESTS = {
    # POJ-13. Preserve individual source declarations without importing
    # every pricing, distribution or automation scenario.
    ("business", "rms_pricing_test.go"): (
        "TestBusinessRMSOverrideRejectionIsolationAndSimulationReplay",
        "TestBusinessRMSGovernedApplicationSimulationAndCompensatingRollback",
    ),
    ("business", "journey_rms_test.go"): ("TestBusinessJourneyRMSUnknownChannelOutcomeNeverSucceeds",),
    # POJ-14. Keep the legacy hospitality guards and offline commands.
    ("business", "pms_access_test.go"): ("TestBusinessPMSManualAccessHandoverReturnAndImmutableEvidence",),
    ("business", "pms_completion_test.go"): ("TestBusinessPMSReviewedDeferredCompletionAndBackingRecovery",),
    ("business", "pms_days_test.go"): (
        "TestBusinessPMSNightAuditSnapshotFenceSingleCloseAndImmutableReport",
    ),
    ("business", "pms_offline_test.go"): (
        "TestBusinessPMSOfflineStaleAssignmentDurableTaskAndRealReplay",
    ),
    ("business", "s16_operations_test.go"): (
        "TestBusinessHousekeepingRoomReadyGateInspectionSeparationAndMaintenanceBlock",
        "TestBusinessWorkOrderQuoteApprovalEvidenceVerificationAndWarrantyRework",  # POJ-20
    ),
    # POJ-34. Keep original real-database contention and row invariants.
    ("business", "security_concurrency_test.go"): (
        "TestBusinessConcurrentRoleVersionsAndInvitationCreation",
        "TestBusinessConcurrentApprovalDecisionsCommitOnce",
    ),
    ("business", "pms_test.go"): ("TestBusinessPMSConcurrentPhysicalAssignmentAndHazardHold",),
    ("business", "reservations_test.go"): ("TestBusinessReservationConcurrentAcceptanceCannotDoubleBook",),
    # POJ-16. Keep source policy snapshots, independent levels and live scope.
    ("business", "approvals_http_test.go"): ("TestBusinessDurableMultiLevelApprovalsAndPolicyVersion",),
    ("business", "temporary_access_test.go"): (
        "TestBusinessDelegationLiveAuthorityExpiryAndNoChaining",
        "TestBusinessEmergencyScopeMFAImmutableReviewAndExpiry",
    ),
    ("owner", "property_test.go"): (
        "TestCoOwnersConsentAndGuardedTransfer",  # POJ-07
        "TestPropertyLifecycleOwnershipVerificationAndEvents",  # POJ-09
    ),
    ("owner", "leads_test.go"): ("TestInquiriesAndViewings",),  # POJ-09
    ("owner", "tenancy_test.go"): ("TestResidentialLeaseLifecycle", "TestUtilitiesAndServiceCharges"),  # POJ-09
}


def helper_source(text, names, tests=()):
    # The reviewed helpers use simple, unindented declaration headers.
    imports = text.split("import (", 1)[1].split("\n)", 1)[0].splitlines()
    declarations = []
    remaining = set(names).union(tests)
    for block in re.split(r"(?=^(?:func |type |var |const ))", text, flags=re.M)[1:]:
        header = re.match(r"(?:func |type |var |const )(?:\(\w+ \*?(\w+)\) )?(\w+)", block)
        if not header:
            continue
        name = ".".join(x for x in header.groups() if x)
        if name in remaining and (not name.startswith("Test") or name in tests):
            remaining.remove(name)
            declarations.append(re.sub(r"(?:\n//[^\n]*)+$", "", block.rstrip()).rstrip())
    if remaining:
        raise ValueError(f"unmatched fixture declarations {sorted(remaining)}")
    body = "\n\n".join(declarations)
    uses = []
    for line in imports:
        if not line.strip():
            continue
        alias, _, path = line.strip().partition('"')
        parts = path.rstrip('"').split("/")
        identifier = alias.strip() or parts[-2 if re.fullmatch("v[0-9]+", parts[-1]) else -1]
        if re.search(r"(?:(?<![\w.])|\.\.\.)" + re.escape(identifier) + r"\.", body):
            uses.append(line)
    if "testkit.NewDatabase(" in body:
        uses.append('\t"' + HOST + 'internal/originfixture"')
    if uses:
        body = "import (\n" + "\n".join(sorted(uses, key=lambda x: x.split('"')[1])) + "\n)\n\n" + body
    return "package integration\n\n" + body + "\n"


# The passport and platform routes are separately pinned extensions of the original contract.
PASSPORT_CONTRACT = r'''	read("contracts/schemas/property-operations-passport.schema.json", &payments)
	if !reflect.DeepEqual(payments.Operations, []string{
		"GET /api/v1/business/properties/{property_id}/passport",
		"GET /api/v1/business/properties/{property_id}/passport/offers",
		"POST /api/v1/business/properties/{property_id}/passport/components/{component_id}/decide",
		"GET /api/v1/business/properties/{property_id}/passport/components/{component_id}/report",
		"GET /api/v1/business/properties/{property_id}/passport/grants",
		"POST /api/v1/business/properties/{property_id}/passport/grants",
		"POST /api/v1/business/properties/{property_id}/passport/grants/{grant_id}/revoke",
		"GET /api/v1/business/properties/{property_id}/passport/legal-reviews",
		"POST /api/v1/business/properties/{property_id}/passport/legal-reviews",
		"GET /api/v1/business/properties/{property_id}/passport/cases",
		"POST /api/v1/business/properties/{property_id}/passport/cases/{case_id}/answer",
	}) {
		t.Fatal("Business property passport contract drift")
	}
	for _, op := range payments.Operations {
		candidate[op] = 0
	}
	read("contracts/schemas/property-operations-market.schema.json", &payments)
	if !reflect.DeepEqual(payments.Operations, []string{
		"GET /api/v1/business/market-offers",
		"POST /api/v1/business/market-offers",
		"GET /api/v1/business/market-offers/{id}",
		"POST /api/v1/business/market-offers/{id}/transitions",
		"GET /api/v1/business/development-offers",
		"POST /api/v1/business/development-offers",
		"GET /api/v1/business/development-offers/{id}",
		"POST /api/v1/business/development-offers/{id}/transitions",
		"GET /internal/v1/business-supply/market-offers/{id}",
		"POST /internal/v1/business-supply/customer-records",
		"GET /internal/v1/business-supply/customer-records/{domain}/{id}",
		"POST /internal/v1/business-supply/customer-records/{domain}/{id}/actions",
		"GET /api/v1/business/stay-desk/requests",
		"POST /api/v1/business/stay-desk/requests/{id}/answer",
		"GET /internal/v1/business-supply/reservations/{id}/guest-view",
		"POST /internal/v1/business-supply/reservations/{id}/guest-requests",
		"POST /internal/v1/business-supply/reservations/{id}/guest-requests/{request_id}/withdraw",
	}) {
		t.Fatal("Company offer contract drift")
	}
	for _, op := range payments.Operations {
		candidate[op] = 0
	}
	read("contracts/schemas/property-operations-platform-decision.schema.json", &payments)
	if !reflect.DeepEqual(payments.Operations, []string{
		"POST /internal/v1/business-supply/platform/organisations/{org}/decisions",
		"POST /internal/v1/business-supply/platform/organisations/{org}/listings/{id}/decisions",
	}) {
		t.Fatal("Platform decision contract drift")
	}
	for _, op := range payments.Operations {
		candidate[op] = 0
	}
'''


def adapt(origin, filename, text, helpers):
    text = text.replace(PREFIX + ORIGINS[origin] + "/", HOST + "origins/" + origin + "/")
    # An empty list selects only the named journey. None keeps a full file.
    if helpers is not None:
        text = helper_source(text, helpers, JOURNEY_TESTS.get((origin, filename), ()))
    if origin == "owner":
        if filename == "events_test.go":
            text = text.replace("../../../../contracts/events/owners/", "../../../../../../contracts/events/owners/")
        if filename == "harness_test.go":
            text = text.replace("testkit.NewDatabase(t, migrations.FS)", 'originfixture.New(t, "po_owner", migrations.FS)')
            text = text.replace("app.Build(context.Background(), cfg, logger, ov)", "app.BuildOnPool(cfg, logger, ov, h.db.Pool)")
    else:
        if filename in {"contracts_test.go", "pms_automation_test.go"}:
            text = text.replace('"../../../.."', '"../../../../../.."')
        if filename == "contracts_test.go":
            text = text.replace("\tsort.Strings(registered)", '\t// Each extension has its own pinned, checked contract. The complete\n\t// legacy inventory must still match both original handoff files.\n\tcandidate := map[string]int{}\n\tfor _, pair := range []struct{ file, operation, cited string }{\n\t\t{"company-review", "lifecycle/reviews", "lifecycle"},\n\t\t{"representative-verification", "representative-verification", "representative"},\n\t} {\n\t\tvar spec struct {\n\t\t\tOperation string `json:"x-operation"`\n\t\t\tCited     string `json:"x-cited-operation"`\n\t\t}\n\t\tread("contracts/schemas/property-operations-"+pair.file+".schema.json", &spec)\n\t\tconst prefix = "POST /api/v1/business/organisation/"\n\t\tif spec.Operation != prefix+pair.operation || spec.Cited != prefix+pair.cited {\n\t\t\tt.Fatal("candidate operation drift", pair.file)\n\t\t}\n\t\tcandidate[spec.Operation] = 0\n\t}\n\tlegacy := []string{}\n\tfor _, name := range registered {\n\t\tif _, ok := candidate[name]; ok {\n\t\t\tcandidate[name]++\n\t\t} else {\n\t\t\tlegacy = append(legacy, name)\n\t\t}\n\t}\n\tfor path, count := range candidate {\n\t\tif count != 1 {\n\t\t\tt.Fatalf("registered %d routes for %s", count, path)\n\t\t}\n\t}\n\tregistered = legacy\n' + "\tsort.Strings(registered)", 1)
            text = text.replace("\tlegacy := []string{}", "\tvar payments struct {\n\t\tOperations []string `json:\"x-business-operations\"`\n\t}\n\tread(\"contracts/schemas/property-operations-project-payment.schema.json\", &payments)\n\tif !reflect.DeepEqual(payments.Operations, []string{\n\t\t\"GET /api/v1/business/project-authorizations/{id}/payments/payables\",\n\t\t\"POST /api/v1/business/project-authorizations/{id}/payments/preview\",\n\t\t\"POST /api/v1/business/project-authorizations/{id}/payments/authorize\",\n\t\t\"GET /api/v1/business/project-authorizations/{id}/payments/{charge}\",\n\t\t\"POST /api/v1/business/project-authorizations/{id}/payments/{charge}/checkout\",\n\t\t\"POST /api/v1/business/project-authorizations/{id}/payments/{charge}/allocate\",\n\t\t\"POST /api/v1/business/project-authorizations/{id}/payments/{charge}/external\",\n\t\t\"POST /api/v1/business/project-authorizations/{id}/payments/{charge}/release\",\n\t\t\"GET /api/v1/business/project-authorizations/{id}/payments/{charge}/refunds/{refund}\",\n\t\t\"GET /internal/v1/business-supply/project-authorizations/{id}/charges/{charge}\",\n\t}) {\n\t\tt.Fatal(\"Business project payment contract drift\")\n\t}\n\tfor _, op := range payments.Operations {\n\t\tcandidate[op] = 0\n\t}\n" + "\tlegacy := []string{}", 1)
        if filename == "contracts_test.go":
            text = text.replace("\tlegacy := []string{}", PASSPORT_CONTRACT + "\tlegacy := []string{}", 1)
        # Extend only the complete project fixture, preserving both original paths.
        if filename == "project_authority_test.go":
            text = text.replace("func exerciseBusinessProject(t *testing.T, complete bool) {",
                                "func exerciseBusinessProject(t *testing.T, complete bool, linked ...bool) {", 1)
            text = text.replace("\t\tc.must(c.owner, \"POST\", final, decision, 200)",
                                "\t\tif len(linked) > 0 && linked[0] {\n\t\t\texerciseMilestone(c, final, grant, budget.ID, outcome.Total, decision)\n\t\t\treturn\n\t\t}\n\t\tc.must(c.owner, \"POST\", final, decision, 200)", 1)
        if filename == "auth_test.go":
            text = text.replace("testkit.NewDatabase(t, schema)", 'originfixture.New(t, "po_business", schema)')
    return text


def verify(origin, seed=False):
    base = "services/" + ORIGINS[origin] + "/tests/integration/"
    plan = json.loads((HERE / "provider-tests.v1.json").read_text(encoding="utf-8"))[origin]
    archive = subprocess.check_output(["git", "-c", "core.autocrlf=false", "archive", PIN, base, MATRIX], cwd=REPO)
    with tarfile.open(fileobj=io.BytesIO(archive)) as files:
        matrix = json.load(files.extractfile(MATRIX))
        rows = matrix["requirements"] + matrix["journeys"] + matrix["legacy_v5"]["rows"]
        named = {(name, path.removeprefix(base)) for row in rows
                 for name, path in row.get("test_sources", {}).items() if path.startswith(base)}
        if set(plan["sources"]) != {p for _, p in named} or set(plan["sources"]) & set(plan["helpers"]):
            raise ValueError("fixture selection changed from original Provider matrix")
        output = {}
        # POJ-11 keeps all four original shortlet tests and the helpers
        # required by Provider. Verify this complete file separately from
        # the unchanged selection of matrix-mapped test sources.
        journeys = ["shortlet_test.go"] if origin == "owner" else []
        if any(filename not in plan["helpers"] for source, filename in JOURNEY_TESTS if source == origin):
            raise ValueError("journey test fixture is missing")
        if set(journeys) & set(plan["helpers"]):
            raise ValueError("journey sources must remain intact")
        for filename in plan["sources"] + journeys + list(plan["helpers"]):
            if not re.fullmatch(r"[a-z0-9_]+_test\.go", filename):
                raise ValueError("invalid test path")
            text = files.extractfile(base + filename).read().decode().replace("\r\n", "\n")
            output[filename] = adapt(origin, filename, text, plan["helpers"].get(filename))
    package = HERE / origin / "tests/integration"
    manager = runpy.run_path(str(HERE / "owner_manager_changes.py"))
    for filename, expected in output.items():
        if origin in ("owner", "business"):
            expected = manager["apply"]("tests/integration/" + filename, expected.encode(), origin).decode()
        dest = package / filename
        if seed and not dest.exists():
            dest.parent.mkdir(parents=True, exist_ok=True)
            with dest.open("x", encoding="utf-8", newline="\n") as f:
                f.write(expected)
        if not dest.is_file() or "tests/integration/" + filename not in REWRITTEN[origin] and dest.read_text(encoding="utf-8") != expected:
            raise ValueError(f"retained {origin} fixture differs from reviewed source: {filename}")
    added = {
        "owner": {"service_charge_test.go", "agreement_cancellation_test.go", "auth_test.go", "blocked_sign_in_test.go", "listing_resume_test.go", "payment_origin_test.go", "application_scope_test.go", "assignment_atomicity_test.go", "sale_finding_scope_test.go", "shortlet_price_test.go", "passport_test.go", "professional_client_test.go"},
        "business": {"auth_http_test.go", "mfa_test.go", "mfa_delivery_test.go", "notification_events_test.go", "passwordless_upgrade_test.go", "approval_notification_test.go", "kpi_definitions_test.go", "company_review_test.go", "platform_hold_test.go", "project_milestone_test.go", "representative_test.go", "passport_test.go", "professional_client_test.go", "market_desk_test.go", "stay_desk_test.go"},
    }[origin]
    if {p.name for p in package.glob("*.go")} != set(output) | added:
        raise ValueError("unexpected retained tests")
    print(f"{origin}: {len(named)} mapped tests in {len(plan['sources'])} intact files plus {len(plan['helpers'])} fixture files")
    return {"tests/integration/" + name for name in set(output) | added}


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--seed", action="store_true")
    parser.add_argument("origin", choices=ORIGINS)
    options = parser.parse_args()
    verify(options.origin, options.seed)
