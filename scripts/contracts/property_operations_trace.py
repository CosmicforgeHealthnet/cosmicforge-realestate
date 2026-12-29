"""Trace pinned source declarations to checked-in code without assigning test outcomes."""
from collections import defaultdict
import ast
import hashlib
import json
from pathlib import Path
import re
import runpy

SERVICE = "services/property-operations-service"
ARCHIVES = {"owner": "archive/individual-owner-service", "business": "archive/business-operations-service"}
PM_SERVICE = "services/property-manager-service"
OWNER_MAP = Path("docs/product/individual-owner/IMPLEMENTATION_COVERAGE.md")
BUSINESS_MAP = Path("docs/implementation/real-estate-final-specification-closure-matrix.md")

# These are historical scope limits, separate from current execution status.
SCOPE_NOTES = {
    "BO-SEC-24": "Release evidence requires the final SHA and staging deployment.",
    "BO-SEC-26": "Production activation depends on external providers.",
    "BO-SEC-27": "A competitive superiority claim requires measured live outcomes.",
    "BO-APPENDIX-A": "Research bibliography. The baseline identifies no executable behavior.",
    "BO-ANNEX-J": "Repository closure leaves staging deployment evidence separate.",
    "PM-AB-01": "The original workflow and image evidence concerns 6f8115a only. The final SHA needs independent evidence.",
}

# Reviewed test selections supplement literal names in the historical registers.
# These name an affected invariant only, never a pass or full-section coverage.
CANDIDATES = {
    "IO-SEC-02": "TestOwnerRealProcessTracingAndReadinessRecovery",
    "IO-SEC-05": "TestOwnerAccountJourneyThroughGateway TestOriginSessionsRequireVerifiedProofAndPreserveWorkspaceSeparation",
    "IO-SEC-06": "TestPropertyOperationsMigrationRoundTripAndPopulatedDownGuard",
    "IO-SEC-08": "TestOwnerFunctionalJourneyWithRealServices",
    "IO-SEC-09": "TestDelegatedCommandsReAuthorizedAtTheOwnerSource",
    "IO-SEC-10": "TestOwnerConsumesRealProducerEvents",
    "IO-SEC-12": "TestOwnerFunctionalJourneyWithRealServices TestOwnerConsumesRealProducerEvents",
    "IO-SEC-14": "TestOwnerFunctionalJourneyWithRealServices",
    "IO-SEC-16": "TestOriginSessionsRequireVerifiedProofAndPreserveWorkspaceSeparation",
    "IO-SEC-17": "TestRetainedOwnerPaymentEventAuthority TestOwnerSupplyInvoice",
    "IO-SEC-18": "TestOwnerRealProcessTracingAndReadinessRecovery",
    "IO-SEC-20": "TestPropertyOperationsMigrationRoundTripAndPopulatedDownGuard",
    "IO-V5-02": "TestOwnerAccountJourneyThroughGateway",
    "IO-V5-04": "TestCoOwnersConsentAndGuardedTransfer",
    "IO-V5-05": "TestPropertyLifecycleOwnershipVerificationAndEvents TestPropertyListRequiresCurrentWorkspaceGrant",
    "IO-V5-06": "TestPropertyLifecycleOwnershipVerificationAndEvents",
    "IO-V5-10": "TestInquiriesAndViewings",
    "IO-V5-11": "TestInquiriesAndViewings",
    "IO-V5-12": "TestApplicationInquiryScope",
    "IO-V5-13": "TestResidentialLeaseLifecycle",
    "IO-V5-14": "TestResidentialLeaseLifecycle",
    "IO-V5-15": "TestPMJ08TenancyAgreementNoticeMoveOutRealProcess",
    "IO-V5-16": "TestUtilitiesAndServiceCharges TestCanonicalMaintenanceOriginFixture",
    "IO-V5-17": "TestPMJ11LandFitOutProfessionalRealProcess",
    "IO-V5-18": "TestSaleDiligenceFindingScope TestPMJ11LandFitOutProfessionalRealProcess",
    "IO-V5-19": "TestSaleDiligenceFindingScope TestCoOwnersConsentAndGuardedTransfer",
    "IO-V5-20": "TestShortletBookingRaceApprovalStayAndDamageClaim TestShortletPlatformPaymentRefundsAndHoldExpiry",
    "IO-V5-21": "TestManagerMonthlyCapAndExplainedEmergencyApprovals TestDelegatedCommandsReAuthorizedAtTheOwnerSource",
    "IO-V5-22": "TestMaintenancePlatformQuotesManagerLimitsCompletionAndWarranty TestMaintenanceSelfSourcedDisputePreventiveAndCancel",
    "IO-V5-23": "TestProfessionalAppointmentDueDiligence TestSaleDiligenceFindingScope",
    "IO-V5-29": "TestMaintenanceInsurerReferral",
    "IO-V5-30": "TestShortletPropertyClockAndAccessWindow",
    "BO-SEC-03": "TestVerifiedBusinessWorkspaceKeepsStaffAndPropertyAuthoritySeparate TestBusinessDurableMultiLevelApprovalsAndPolicyVersion",
    "BO-SEC-04": "TestCanonicalBusinessPropertyGraphFixture",
    "BO-SEC-05": "TestPropertyOperationsMigrationRoundTripAndPopulatedDownGuard",
    "BO-SEC-08": "TestBusinessRMSGovernedApplicationSimulationAndCompensatingRollback TestBusinessJourneyRMSUnknownChannelOutcomeNeverSucceeds",
    "BO-SEC-09": "TestBusinessReservationConcurrentAcceptanceCannotDoubleBook",
    "BO-SEC-10": "TestBusinessPMSNightAuditSnapshotFenceSingleCloseAndImmutableReport",
    "BO-SEC-16": "TestBusinessRegisteredRoutesMatchOpenAPIAndOfficialPostman",
    "BO-SEC-17": "TestBusinessOriginAudienceAndAliases",
    "BO-SEC-21": "TestBusinessBridgeRequiresPrivateBinding TestBusinessDelegationLiveAuthorityExpiryAndNoChaining",
    "BO-SEC-22": "TestBusinessConcurrentApprovalDecisionsCommitOnce TestBusinessReservationConcurrentAcceptanceCannotDoubleBook",
    "BO-SEC-23": "TestBusinessRegisteredRoutesMatchOpenAPIAndOfficialPostman",
    "BO-D-02": "TestVerifiedBusinessWorkspaceKeepsStaffAndPropertyAuthoritySeparate",
    "BO-D-03": "TestBusinessConcurrentRoleVersionsAndInvitationCreation TestBusinessDelegationLiveAuthorityExpiryAndNoChaining",
    "BO-D-04": "TestBusinessDurableMultiLevelApprovalsAndPolicyVersion",
    "BO-D-05": "TestCanonicalBusinessPropertyGraphFixture",
    "BO-D-06": "TestVerifiedBusinessWorkspaceKeepsStaffAndPropertyAuthoritySeparate",
    "BO-D-13": "TestBusinessProjectCertifiedMilestone",
    "BO-D-15": "TestBusinessPMSConcurrentPhysicalAssignmentAndHazardHold",
    "BO-D-16": "TestBusinessReservationConcurrentAcceptanceCannotDoubleBook",
    "BO-D-17": "TestBusinessHousekeepingRoomReadyGateInspectionSeparationAndMaintenanceBlock",
    "BO-D-18": "TestBusinessRMSGovernedApplicationSimulationAndCompensatingRollback",
    "BO-D-19": "TestPartnerPropertyManagerDelegatedActionAndRevocation",
    "BO-D-20": "TestBusinessWorkOrderQuoteApprovalEvidenceVerificationAndWarrantyRework TestBusinessManagerWarranty",
    "BO-D-21": "TestPartnerProfessionalAppointmentFindingCertificationAndGrant",
    "BO-D-25": "TestBusinessRepresentativeHandover",
    "BO-D-28": "TestBusinessPMSManualAccessHandoverReturnAndImmutableEvidence",
    "BO-D-30": "TestBusinessRMSOverrideRejectionIsolationAndSimulationReplay TestBusinessJourneyRMSUnknownChannelOutcomeNeverSucceeds",
    "BO-D-31": "TestBusinessReservationConcurrentAcceptanceCannotDoubleBook",
    "BO-D-38": "TestBusinessPMSNightAuditSnapshotFenceSingleCloseAndImmutableReport",
    "BO-D-41": "TestBusinessPMSOfflineStaleAssignmentDurableTaskAndRealReplay",
    "BO-ANNEX-E": "TestBusinessRegisteredRoutesMatchOpenAPIAndOfficialPostman",
    "BO-ANNEX-F": "TestBusinessDurableMultiLevelApprovalsAndPolicyVersion",
}


def fingerprint(value):
    return hashlib.sha256(json.dumps(value, sort_keys=True).encode()).hexdigest()


def source_reviews(read):
    reviews = defaultdict(list)
    for pos, line in enumerate(read(OWNER_MAP).splitlines(), 1):
        m = re.match(r"^\| 13\.(\d+) \|", line)
        if m:
            reviews[f"IO-V5-{int(m[1]):02}"].append((OWNER_MAP, pos, line))
            continue
        m = re.match(r"^## Section (\d+) ", line)
        if m:
            reviews[f"IO-SEC-{int(m[1]):02}"].append((OWNER_MAP, pos, line))
    for pos, line in enumerate(read(BUSINESS_MAP).splitlines(), 1):
        m = re.match(r"^\| (S(\d+)|D\.(\d+)|App\. ([AB])|([E-J])(?:\.\d+)?) \|", line)
        if not m:
            continue
        key = (f"SEC-{int(m[2]):02}" if m[2] else f"D-{int(m[3]):02}" if m[3] else
               "APPENDIX-" + m[4] if m[4] else "ANNEX-" + m[5])
        reviews["BO-" + key].append((BUSINESS_MAP, pos, line))
    return reviews


def test_index(root):
    tests, files = defaultdict(list), defaultdict(list)
    for area in ("services", *ARCHIVES.values(), "gateway/api-gateway", "shared/go", "tests/e2e"):
        for p in sorted((root / area).rglob("*_test.go"), key=lambda f: f.as_posix()):
            path = p.relative_to(root).as_posix()
            parts = path.split("/")
            if any(d in parts for d in ("testdata", "vendor", ".git")):
                continue
            for name in re.findall(r"^func (Test[A-Z]\w*)\(", p.read_text(encoding="utf-8-sig"), re.M):
                tests[name].append(path)
                files[p.stem].append((name, path))
    return tests, files


def module_for(owner):
    names = {path.split("/")[-1]: f"{SERVICE}/origins/{origin}" for origin, path in ARCHIVES.items()}
    names.update({"api-gateway": "gateway/api-gateway", "artisan-service": "services/vendor-artisan-service",
                  "tests/e2e": "tests/e2e", "docs": "docs", "scripts": "scripts", "postman": "postman", "ci": ".github/workflows"})
    return names.get(owner, "services/" + owner if owner.endswith("-service") else "")


def route_key(path):
    return re.sub(r"\{[^}]+\}", "{}", path)


def sources(row, origin, detail, reviews, pm):
    # Each source column below is scoped to one original requirement. Never
    # search across adjacent spec rows, or treat a guessed path as a route.
    table = api = security = tests = ""
    impacts = []
    links = []
    if origin == "pm":
        item = pm[row["id"][3:]]
        table, api, security, tests = (item[field] for field in ("table", "api", "security", "named_test"))
        if row["id"] == "PM-REG-01":
            # The named_test field says only "tests/e2e (all)". Four exact
            # symbols appear in this one row's requirement text.
            tests += " " + item["behavior"]
        impacts = [item[x] for x in ("dependency", "event") if item[x]]
    for path, number, line in reviews.get(row["id"], ()):
        links.append(f"{path.as_posix()}#L{number}")
        fields = [v.strip() for v in line.strip("|").split("|")]
        if origin == "owner":
            tests += " " + line
            if row["id"].startswith("IO-V5-") and len(fields) == 5:
                # The historical dependency column includes older activation
                # states. Do not copy those states into candidate readiness.
                impacts.append(fields[4].removesuffix(" BLOCKED"))
        elif row["id"].startswith("BO-D-"):
            table, api, security, tests = fields[3], fields[4], fields[6], fields[7]
            impacts.append(fields[5])
        elif row["id"].startswith(("BO-SEC-", "BO-APPENDIX-")):
            table, api, security, tests = fields[4], fields[5], fields[8], fields[9]
            impacts.append(fields[6])
        else:
            tests += " " + fields[-1]
    if origin == "business" and row["id"].startswith("BO-D-"):
        for name, value in re.findall(r"^\| ([^|]+?) \| ([^|]+?) \|$", detail, re.M):
            if name == "Primary tables":
                table += " " + value
            if name == "Public/API family":
                api += " " + value
            if name == "Internal/external integrations":
                impacts.append(value)
    if row["id"] == "IO-SEC-06":
        table = " ".join(re.findall(r"^.+? {2,}([a-z][a-z0-9_]+) {2,}", detail, re.M))
    if row["id"] in {"IO-SEC-08", "IO-SEC-09"}:
        api = detail
    if row["id"] == "IO-SEC-09":
        impacts.extend(sorted(set(re.findall(r"^\s*([\w-]+-service)\s+", detail, re.M))))
    if row["id"] == "IO-SEC-10":
        impacts.extend(re.findall(r"^([\w.]+\.v\d+)\s+individual-owner-service\s", detail, re.M))
    if origin == "owner" and row["id"].startswith("IO-V5-"):
        for block in detail.split("Primary tables")[1:2]:
            if "Primary public API groups" in block:
                for line in block.split("Primary public API groups", 1)[1].strip("\n").split("\n\n")[0].splitlines():
                    # Preserve the table/API boundary. A route segment such
                    # as /properties does not imply a relation dependency.
                    columns = re.split(r" {2,}", line.strip(), maxsplit=1)
                    if len(columns) == 2:
                        table += " " + columns[0]
                        api += " " + columns[1]
                    elif "/" in line:
                        api += " " + line.strip()
                    else:
                        table += " " + line.strip()
    return table, api, security.strip(" —"), tests, [i for i in impacts if re.search("[a-zA-Z]", i)], links



def routes(root, reports):
    result = defaultdict(set)
    aliases = json.loads((reports / "legacy-origin-operations.json").read_text(encoding="utf-8"))
    current = json.loads((root / "contracts/public/openapi/property-operations.v1.yaml").read_text(encoding="utf-8"))
    public = {(verb.upper(), route_key(path)) for path, spec in current["paths"].items() for verb in spec}
    for op in aliases["operations"]:
        origin = "owner" if op["origin"] == "personal" else "business"
        verb = op["method"]
        view = op["feature_view"]
        alias = f"{verb} {view}" if view and (verb, route_key(view)) in public else ""
        for legacy in op["legacy_paths"]:
            item = (verb, legacy, alias, op["authorization_review"] or "")
            result[origin, route_key(legacy)].add(item)
            prefix = f"/api/v1/{origin}"
            if legacy.startswith(prefix + "/"):
                result[origin, route_key(legacy[len(prefix):])].add(item)
    for spec in ("public/openapi/property-manager.yaml", "internal/openapi/property-manager-service-domain.yaml"):
        spec_data = json.loads((root / "contracts" / spec).read_text(encoding="utf-8"))
        for path, methods in spec_data["paths"].items():
            for method in methods:
                if method in ("get", "post", "put", "patch", "delete"):
                    item = (method.upper(), path, "", methods[method].get("description", ""))
                    result["pm", route_key(path)].add(item)
                    if path.startswith("/api/v1/property-manager/"):
                        result["pm", route_key(path.removeprefix("/api/v1/property-manager"))].add(item)
    return result


def operations(catalogue, origins, api):
    matches = set()
    for verbs, path in re.findall(r"(?<![\w/])((?:(?:GET|POST|DELETE|PUT|PATCH)\b/?)*\s*)(/[\w./{}*-]+)", api):
        # Exclude wildcard groups and missing trailing path segments.
        method = verbs.strip().split("/")
        for origin in origins:
            for item in catalogue.get((origin, route_key(path.rstrip("."))), ()):
                if not verbs.strip() or item[0] in method:
                    matches.add(item)
    return sorted(matches)


def tables(root, reports):
    catalogue = defaultdict(dict)
    with (reports / "source-database-catalogue.v1.jsonl").open(encoding="utf-8") as f:
        for line in f:
            rec = json.loads(line)
            if rec.get("kind") == "relation" and rec["detail"]["kind"] == "r":
                catalogue[rec["origin"].lower()][rec["name"]] = "property_operations_db." + rec["target"]
    doc = root / "docs/implementation/property-manager-database-catalogue.md"
    for table in re.findall(r"^\| \[\x60(\w+)\x60\]", doc.read_text(encoding="utf-8"), re.M):
        catalogue["pm"][table] = "property_manager_db." + table
    return catalogue


def test_refs(identifier, refs, index, files, modules):
    names = set(re.findall(r"\bTest[A-Z]\w*", refs))
    picked = CANDIDATES.get(identifier, "").split()
    unknown = set(picked).difference(index)
    if unknown:
        raise ValueError(f"{identifier} missing reviewed test {sorted(unknown)}")
    active = {}
    archived = {}
    for name in sorted(names.union(picked)):
        hits = index.get(name, [])
        # The PM Postman row names the PM apidoc package explicitly. An
        # identically named Owner generator check is a different contract.
        if identifier.startswith("PM-") and name + " (PM apidoc)" in refs:
            hits = [p for p in hits if p.startswith(PM_SERVICE + "/internal/apidoc/")]
        for path in hits:
            if path.startswith(tuple(f"{folder}/" for folder in ARCHIVES.values())):
                archived.setdefault(name, []).append(path)
            else:
                active.setdefault(name, []).append(path)
    for name, paths in list(active.items()):
        if len(paths) > 1:
            scoped = [p for p in paths if any(p.startswith(prefix + "/") for prefix in modules)]
            if len(scoped) == 1:
                active[name] = scoped
            else:
                del active[name]  # A shared name does not identify a package.
    filenames = re.findall(r"\b(\w+_test)(?:\.go)?\b", refs)
    prefixes = modules + [folder for origin, folder in ARCHIVES.items() if f"{SERVICE}/origins/{origin}" in modules]
    suites = sorted({p for stem in filenames for _, p in files.get(stem, [])
                     if any(p.startswith(folder + "/") for folder in prefixes)})
    return {"named_tests": {n: p[0] for n, p in active.items()}, "archive_tests": archived,
            "unresolved_names": sorted(names - active.keys() - archived.keys()),
            "reviewed_selections": picked, "suite_files": suites}


def overlay_inventory(root):
    """Verify the runner's pinned source set without importing it or running Go."""
    script = f"{SERVICE}/origins/full_regression.py"
    workflow = ".github/workflows/backend.yml"
    if "python3 -B origins/full_regression.py" not in (root / workflow).read_text(encoding="utf-8"):
        raise ValueError("Review the origin integration package runner in Backend")
    tree = ast.parse((root / script).read_text(encoding="utf-8"))
    pins = [ast.literal_eval(node.value) for node in tree.body if isinstance(node, ast.Assign)
            and any(isinstance(t, ast.Name) and t.id == "SOURCES" for t in node.targets)]
    if len(pins) != 1 or pins[0].keys() != ARCHIVES.keys():
        raise ValueError("Review retained origin overlay scopes")
    module = (root / SERVICE / "go.mod").read_text(encoding="utf-8").splitlines()[0].removeprefix("module ")
    # Tests about password storage alone run as the test that replaced them.
    superseded = runpy.run_path(str(root / SERVICE / "origins/passwordless_tests.py"))["SUPERSEDED"]
    packages, by_name = {}, {}
    for origin, service in ARCHIVES.items():
        package = f"{module}/origins/{origin}/tests/integration"
        digest = hashlib.sha256()
        ordinary, tagged, tagged_sources = {}, {}, {}
        src = root / service / "tests/integration"
        for path in sorted(src.glob("*_test.go"), key=lambda f: f.name):
            text = path.read_text(encoding="utf-8")
            digest.update(path.name.encode() + b"\0" + text.encode() + b"\0")
            names = re.findall(r"^func (Test\w+)\(", text, re.M)
            source = path.relative_to(root).as_posix()
            condition = text.splitlines()[0].removeprefix("//go:build ") if text.startswith("//go:build ") else ""
            if condition:
                tagged_sources[source] = condition
            for name in names:
                declaration = {"archive": source, "package": package}
                if (origin, path.name, name) in superseded:
                    declaration["superseded_by"] = superseded[origin, path.name, name]
                if condition:
                    declaration["build_constraint"] = condition
                    tagged[name] = {"archive": source, "build_constraint": condition}
                else:
                    ordinary[name] = source
                by_name[source, name] = declaration
        if (digest.hexdigest(), len(ordinary)) != pins[0][origin]:
            raise ValueError(f"{origin} test sources differ from the pinned regression overlay")
        packages[origin] = {"package": package, "source_sha256": digest.hexdigest(),
                            "ordinary": ordinary, "requires_build_tag": tagged, "tagged_sources": tagged_sources,
                            "superseded": {test: now for (o, _, test), now in superseded.items() if o == origin}}
    return {"runner": script, "workflow": workflow, "packages": packages}, by_name


def enrich(root, reports, matrix, read, pm_path):
    pm = {item["id"]: item for item in json.loads(read(pm_path))["rows"]}
    reviews = source_reviews(read)
    index, files = test_index(root)
    relation_map = tables(root, reports)
    catalogue = routes(root, reports)
    matrix["retained_overlay"], overlay = overlay_inventory(root)
    evidence = defaultdict(list)
    for journey in matrix["journeys"]:
        if journey["status"] != "DONE":
            continue
        for field in ("positive_tests", "negative_tests"):
            for name in journey[field]:
                evidence[name].append((journey, field))
    services = {PM_SERVICE: "pm", **{f"{SERVICE}/origins/{origin}": origin for origin in ARCHIVES}}
    for key, origin in (("owner", "owner"), ("business", "business"), ("property_manager", "pm")):
        rows = matrix[key]
        spec = read(Path(rows[0]["source"]["path"])).splitlines()
        starts = sorted(r["source"]["line"] for r in rows) + [len(spec) + 1]
        for row in rows:
            start = row["source"]["line"]
            detail = "\n".join(spec[start - 1:next(n for n in starts if n > start) - 1])
            table, api, security, tests, impacts, links = sources(row, origin, detail, reviews, pm)
            if origin == "pm":
                labels = pm[row["id"][3:]]["owning_service"].split(" + ")
                modules = [module_for(l) for l in labels if module_for(l) and (root / module_for(l)).is_dir()]
            else:
                labels = [ARCHIVES[origin].split("/")[-1]]
                modules = [f"{SERVICE}/origins/{origin}"]
            origins = [services[m] for m in modules if m in services]
            operations_found = operations(catalogue, origins, api)
            legacy = [f"{method} {path}" for method, path, _, _ in operations_found]
            aliases = sorted({view for _, _, view, _ in operations_found if view})
            policy = sorted({v for _, _, _, v in operations_found if v})
            entities = sorted({relation_map[o][token] for o in origins for token in re.findall(r"\b\w+\b", table)
                               if token in relation_map[o]})
            trace = test_refs(row["id"], tests, index, files, modules)
            if row["id"] == "IO-V5-03":
                # The historical coverage locator still points at property_test.
                # Verify the exact declarations in property2_test.go.
                suite = ARCHIVES["owner"] + "/tests/integration/property2_test.go"
                for name in ("TestBankingAndTaxProfile", "TestPayoutAccountsWithPaymentContract"):
                    if (suite, name) not in overlay or "build_constraint" in overlay[suite, name]:
                        raise ValueError(f"Review historical banking test mapping for {name}")
                    trace["archive_tests"][name] = [suite]
                trace["suite_resolution"] = {
                    "historical_locator": "property_test", "verified_archive": suite,
                    "scope": "Tax profile, unavailable Payment and a Payment contract double for payout cooling-off.",
                }
            if row["id"] in SCOPE_NOTES:
                ref = row["source"]
                trace["scope_note"] = {"reference": links[0] if links else f"{ref['path']}#L{ref['line']}",
                                       "boundary": SCOPE_NOTES[row["id"]]}
            trace["overlay_declarations"] = {
                name: overlay[paths[0], name] for name, paths in trace["archive_tests"].items()
                if len(paths) == 1 and (paths[0], name) in overlay
            }
            trace["source_owners"] = labels
            trace["register_links"] = links
            generated = {}

            def keep(field, value):
                if value and not row[field]:
                    generated[field] = fingerprint(value)
                    row[field] = value

            if origin == "pm" or entities or legacy or any(
                p.startswith(modules[0] + "/") for p in trace["named_tests"].values()
            ):
                keep("target_module", " + ".join(modules))
            keep("entity_map", entities)
            if entities:
                keep("migration_transform", "Separate Property Manager database" if origins == ["pm"]
                     else "Retain source identifiers in the named origin schema")
            keep("legacy_operations", legacy)
            keep("target_operations", legacy + aliases)
            keep("authorization", security or " | ".join(policy))
            keep("consumer_impact", impacts)
            # Link an observed test only when the exact symbol identifies one
            # journey. Shared top-level suites cannot certify unrelated rows.
            fields = defaultdict(set)
            links = []
            for name in trace["named_tests"]:
                hits = evidence[name]
                if len({item["id"] for item, _ in hits}) != 1:
                    continue
                for item, field in hits:
                    fields[field].add(name)
                pointer = matrix["journeys"].index(item)
                links.append({"journey": item["id"], "test": name,
                              "artifact": f"requirement-regression-matrix.json#/journeys/{pointer}/evidence",
                              "result": "Related journey check only. Source group remains separately assessable."})
            for field, names in fields.items():
                keep(field, sorted(names))
            keep("evidence", links)
            row["source_trace"] = {k: v for k, v in trace.items() if v}
            row["source_trace"]["generated"] = generated
