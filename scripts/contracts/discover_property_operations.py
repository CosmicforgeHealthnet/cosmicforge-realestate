#!/usr/bin/env python3
"""PO-01, PO-08 and PO-09 compatibility inventory from Git objects.

python -X utf8 scripts/contracts/discover_property_operations.py [--check]
Requires Git and PyYAML. Pass --source <full sha> for a reviewed source update
before retirement. Concurrent checkout edits do not affect the inventory.
"""
import argparse
import collections
import json
from pathlib import Path
import re
import subprocess

import yaml


ROOT = Path(__file__).resolve().parents[2]
BASELINE = "12ede77a2df4c784309bd038a1b513e91fbe387f"
OUT = ROOT / "docs/implementation/property-operations-consolidation"
SCRIPT = Path(__file__).relative_to(ROOT).as_posix()
OWNER = "individual-owner-service"
BUSINESS = "business-operations-service"
PROVIDER = "vendor-artisan-service"
MATRIX = "docs/implementation/vendor-artisan-requirements-matrix.json"
INVENTORY = "docs/implementation/vendor-artisan-inventory.json"
BUSINESS_INVENTORY = "docs/implementation/business-operations-section-16-api-inventory.json"
ACL = "infrastructure/docker/staging/broker.conf"
REGISTRY = "shared/go/platform/platform.go"
ROUTING = "gateway/api-gateway/internal/routing/routes.go"
VA_ROUTES = "services/vendor-artisan-service/internal/usecases/artisan.go"
METHODS = {"get", "put", "post", "delete", "patch", "head", "options"}
TEST = re.compile(r'^func (Test[A-Z0-9_]\w*)\s*\(', re.M)
SERVICE = re.compile(r'platform\.([A-Za-z]+Service|APIGateway)\b')
VERSION = re.compile(r'"([a-z0-9_.-]+\.v\d+)"')
CONFIG = re.compile(r'\b([A-Z][A-Z_0-9]{2,}(?:URL|BASE|DSN|HOST|NAME|SECRET|PRIVATE|PUBLIC|KEYS?|ISSUER|TOKEN|PASSWORD|AUDIENCE|PREFIX|ADDR|VERSION|KID|PORT|FILE|SERVICE|SIGNING|CREDENTIALS?|DURATION|SECONDS|ENDPOINT|ENABLED|ENV|CERT|TTL|ACCESS|CONFIG))\b')
SITES = {
    "personal": r'individual[-_]owner|IndividualOwner|/api/v1/owner\b|/internal/v1/owner\b|OwnerPrefix|CallOwner|OwnerURL|OwnerConsumer|OwnerEvents|\bOWNER_(?:DB|URL|SERVICE|AUTH|API|JWT|DATABASE|ISSUER|KEY)\w*',
    "corporate": r'business[-_]operations|business-supply|BusinessOperations|/api/v1/business\b|BusinessPrefix|CallBusiness|BusinessURL|BusinessEvent|ConsumeBusiness|\bBUSINESS_(?:DB|URL|SERVICE|AUTH|API|JWT|DATABASE|ISSUER|KEY)\w*',
    "typed": r'["\x27](?:OWNER|BUSINESS|owner|business|BUSINESS_OPERATION|INDIVIDUAL|INDIVIDUAL_OWNER|OWNER_PROPERTY|BUSINESS_PROPERTY|PERSONAL|ORGANISATION|COMPANY)["\x27]',
    "subject": r'realestate\.(?:business|owner|listing|manager\.assignment|maintenance\.request)\.|REALESTATE_(?:BUSINESS_OPERATIONS|OWNER)\b|\.business_operations\.|\.business\.>',
    "adapter": r'cf[_-]?meet|Firebase|whatsapp|smart[_-]?lock|e[_-]?sign(?:ing|ature)|insurer|(?:google|osm|external)[_-]?maps|accounting[_-]?(?:connector|export|adapter)|webhook|channel[_-]?distribution',
}
SITES = {k: re.compile(v, re.I if k == "adapter" else 0) for k, v in SITES.items()}


def checked(condition, detail):
    if not condition:
        raise ValueError(detail)


def read_tree(sha):
    """Use object IDs to avoid checkout and Windows newline conversion."""
    checked(re.fullmatch(r"[a-f0-9]{40}", sha), "use a full lower-case commit ID")
    names = subprocess.check_output(["git", "ls-tree", "-r", "-z", sha], cwd=ROOT)
    files = {}
    paths = {}
    for record in names.split(b"\0"):
        if not record:
            continue
        meta, name = record.decode().split("\t", 1)
        mode, kind, oid = meta.split()
        paths[name] = oid
        if mode not in ("100644", "100755") or kind != "blob":
            continue
        if ".env" in name and not name.endswith((".example", ".template", ".sample")):
            continue
        if name.endswith((".go", ".mod", ".work", ".py", ".sh", ".ps1", ".yaml", ".yml", ".md", ".sql",
                          ".conf", ".json", ".example", ".sample", ".template", ".toml", ".ts", ".tsx",
                          ".js", ".jsx", ".dart", ".html", ".tf", ".service", "Dockerfile", "Makefile")):
            files[name] = oid
    data = {}
    with subprocess.Popen(["git", "cat-file", "--batch"], cwd=ROOT, stdin=subprocess.PIPE, stdout=subprocess.PIPE) as git:
        for name, oid in files.items():
            git.stdin.write((oid + "\n").encode())
            git.stdin.flush()
            _, kind, size = git.stdout.readline().split()
            raw = git.stdout.read(int(size))
            checked(kind == b"blob" and git.stdout.read(1) == b"\n", name)
            data[name] = raw.decode("utf-8-sig", errors="replace").replace("\r\n", "\n")
        git.stdin.close()
        checked(git.wait() == 0, "could not read Git objects")
    return data, paths


def component(name):
    parts = name.split("/")
    return parts[1] if parts[0] in ("services", "gateway") else "/".join(parts[:2]) if parts[0] == "shared" else parts[0]


def runtime(name):
    return "artisan-service" if name == PROVIDER else name


def table(lines, *cols):
    lines += ["", "| " + " | ".join(cols) + " |", "| " + " | ".join(["---"] * len(cols)) + " |"]


def row(lines, *cols):
    def safe(x):
        return str(x).replace("\n", " ").replace("|", r"\|")
    lines.append("| " + " | ".join(map(safe, cols)) + " |")


def heading(title, sha):
    return ["# " + title, "", f"Source tree `{sha}`. Generated by `{SCRIPT}`. Run with `--check` to verify.",
            "", "**BASELINE_PRESENT** identifies source evidence only. Every target regression is **OPEN**. "
            "No new test result, runtime cutover or final image evidence is inferred.", ""]


def lines_json(obj):
    return json.dumps(obj, indent=2, ensure_ascii=False, sort_keys=True) + "\n"


def require_tests(tests, mapping):
    for name, path in mapping.items():
        checked(name in tests[path], f"unresolved test: {path} {name}")


def authority(group, title):
    if group in ("J01", "J39"):
        return "Recheck the 11-component target, retained Provider image, legacy runtime and both prefixes."
    if group == "J43":
        return "Require full log, digest, contention and final SHA checks for the consolidated topology."
    if group == "J26":
        return "Personal work request, property, payer and accepted quote stay bound to the individual."
    if group == "J27":
        return "Business assignment, organisation, maker/checker and budget stay bound to that workspace."
    if group == "J28":
        return "Revalidate the PM mandate, permission version, spend and approval at each source commit."
    if group in ("J35", "J41"):
        return "Professional retains construction and inspection. Property Operations controls property and budget."
    if re.search(r"financial|payment|refund|payout|invoice|settlement", title, re.I):
        return "Preserve the originating payer and quote. Payment retains allocation, refund and payout authority."
    if re.search(r"procure|manufactur|warehouse|inventory|equipment|delivery|rental|checkout|return|warranty|fulfil", title, re.I):
        return "Keep Provider stock, custody and supply obligations. Verify personal, corporate and delegated source approvals."
    if re.search(r"maintenance|work request|repair|job|crew|service|emergency|appointment|schedule|booking", title, re.I):
        return "Keep provider execution and evidence. Resolve property, asset, occupant and approval from the original workspace."
    if re.search(r"role|account|staff|identit|auth|privacy|consent|communication", title, re.I):
        return "Keep Provider identity, roles and grants separate. Recheck original actor, consent, organisation and revocation."
    return "Keep independent Provider authority. Preserve source kind, original IDs, historical digests and idempotency."


def provider_local_evidence(sha, tests):
    evidence_path = OUT / "provider-local-evidence.json"
    evidence = json.loads(evidence_path.read_text(encoding="utf-8"))
    by_test = {}
    if evidence["baseline_sha"] != sha:
        return None, by_test
    checked(evidence["scope"] == "LOCAL_DEVELOPMENT", "Provider local evidence scope")
    run_ids = set()
    for run in evidence["runs"]:
        run_id = run["id"]
        checked(run_id not in run_ids, "duplicate Provider evidence run " + run_id)
        run_ids.add(run_id)
        artifact = run["artifact"]
        checked(Path(artifact).name == artifact and (OUT / artifact).is_file(),
                "missing Provider evidence artifact " + artifact)
        require_tests(tests, run["tests"])
        for name, path in run["tests"].items():
            by_test.setdefault((name, path), []).append(run_id)
    return evidence, by_test


def provider_map(src, sha, tests):
    original = json.loads(src[MATRIX])
    inv = json.loads(src[INVENTORY])
    keys = ["public_operations", "internal_operations", "event_schemas", "durable_consumers", "sweep_calls"]
    counts = {k: len(inv[k]) for k in keys}
    checked(list(counts.values()) == [526, 206, 98, 18, 55], "review updated Provider registry")
    checked(inv["counts"]["migration_heads"][PROVIDER] == 208, "review Provider migration head")
    local_evidence, evidence_by_test = provider_local_evidence(sha, tests)
    special = {1, 14, 39} | set(range(16, 23)) | set(range(25, 37)) | set(range(38, 44))
    result = {
        "source_sha": sha, "source_matrix": MATRIX, "source_inventory": INVENTORY,
        "baseline_counts": counts, "image": PROVIDER, "runtime": runtime(PROVIDER),
        "database": "artisan_db", "actor_domain": "artisan", "prefixes": ["/api/v1/vendor-artisan", "/api/v1/artisan"],
        "v5_document_sha256": original["legacy_v5"]["sha256"], "certification": "OPEN", "target_sha": None,
        "current_pass_evidence": local_evidence, "rows": [],
    }
    out = heading("Vendor & Artisan regression map", sha)
    out += [
        "Source [matrix](../vendor-artisan-requirements-matrix.json) and [inventory](../vendor-artisan-inventory.json). "
        "Source/image `vendor-artisan-service` retains `artisan-service` as runtime, issuer, audience and producer, "
        "`artisan` as actor domain and `artisan_db` as its independent store. Preserve `/api/v1/vendor-artisan` and `/api/v1/artisan`, "
        "one session and idempotency domain, 208 migrations, 526 operations per prefix, 206 internal operations, "
        "98 event schemas, 18 durables and 55 sweep calls.", "",
        "The [machine-readable map](vendor-artisan-regression-map.json) retains prior evidence, exact test paths, source paragraph hashes "
        "and all requirement links. Prior evidence is historical. Priority includes J01 and J39 for topology and the plan’s explicit "
        "journeys through the new source authority. All other checks still require reruns. Preserve both legacy module test sets in the "
        "combined log manifest and require the full 11-image certification at one SHA.", "",
    ]
    if local_evidence:
        out.append("## Local named observations")
        out.append("")
        for run in local_evidence["runs"]:
            out.append(f"- {len(run['tests'])} passing named checks. [{run['id'].replace('-', ' ').capitalize()}]({run['artifact']})")
        out += ["", "The local column counts observed checks for each row. Exact final staging certification remains open.", ""]
    seen = set()
    named = set()
    for key, items, count in (("requirements", original["requirements"], 428), ("journeys", original["journeys"], 43),
                              ("legacy_v5", original["legacy_v5"]["rows"], 133)):
        checked(len(items) == count, key)
        out.append(f"\n## {key.replace('_', ' ').title()} ({count})")
        table(out, "ID", "Scope", "Consolidation check", "Named source tests", "Local checks", "Target")
        for item in items:
            identity = item["id"]
            checked(identity not in seen and item["status"] == "DONE", identity)
            seen.add(identity)
            title = item.get("title", item.get("topic"))
            mapping = item.get("test_sources", {item["test_name"]: item["test_name"]})
            checked(mapping and set(mapping) == set(x.strip() for x in item["test_name"].split(",")), identity)
            if "test_sources" in item:
                require_tests(tests, mapping)
            else:
                checked(item["test_name"] in src, identity)
            named.update(mapping.items())
            group = {"kind": key, "id": identity, "title": title, "baseline_status": item["status"],
                     "baseline_evidence": item["evidence"], "test_sources": mapping, "status": "OPEN",
                     "target_pass_evidence": None, "check": authority(identity, title)}
            for attr in ("paragraph", "source_sha256", "section", "sections", "requirements", "code_path"):
                if attr in item:
                    group[attr] = item[attr]
            if key == "legacy_v5":
                checked(set(item["requirements"]) <= seen, identity)
                group["check"] += " Recheck " + ", ".join(item["requirements"]) + "."
            if key == "journeys":
                group["priority"] = int(identity[1:]) in special
            matches = {test: evidence_by_test[test, path] for test, path in sorted(mapping.items())
                       if (test, path) in evidence_by_test}
            if matches:
                group["target_pass_evidence"] = {"scope": "LOCAL_DEVELOPMENT", "runs_by_test": matches}
            result["rows"].append(group)
            row(out, identity, title, group["check"], ", ".join(sorted(mapping)), str(len(matches)), "OPEN")
    result["named_test_count"] = len(named)
    out.append(f"\n## Source tests ({len(named)} distinct name and file pairs)")
    table(out, "Test", "File at baseline")
    for test, path in sorted(named):
        row(out, test, path)
    return result, out


# Mandatory checks are explicit regression assignments. Existence in the
# pinned source is enforced. They do not imply measured route coverage.
OBLIGATIONS = [
    ("property-manager-service", "Keep manager identity, staff, fees and agreements independent. Recheck assignment, capability, source version, org, property/unit, expiry, spend, digest and revocation immediately before commit. Deduplicate receipt and fee by original command.",
     "TestDelegatedCommandsAgainstOwnerSource TestDelegatedCommandsAgainstBusinessSource TestOwnerMandatesOverRealJetStream TestMandateAcceptanceLiveAuthorizationDelegatedActionAndRevocation TestPMJ20DelegatedCommandsAndRevocationRealProcess TestPMJ22EventResilienceAndWorkerRestartRealProcess"),
    ("payment-service", "Retain legal party, wallet, accepted quote, authority, approval digest, obligation and currency. Reconcile journals, unknown captures, settlements, deposits, holds, refunds, payouts and callbacks by original reference. Never infer ownership from membership or resubmit a terminal transfer.",
     "TestIndividualSupplyInvoice TestServiceBookingRefund TestTradeMilestonePayout TestPMJ10MaintenanceArtisanCollectionRealProcess TestPMJ10BusinessMaintenanceArtisanRealProcess TestAdminFinancialPolicyAuthoringAcrossServices"),
    ("verification-service", "Keep requester, subject kind and scoped evidence separate. Recheck expiry, revocation and representative authority before publication. Deny foreign evidence reuse or an unverified role upgrade.",
     "TestFinancialAttestationFollowsTheVerification TestOutboxRelayToJetStreamWithRecoveryAndContracts TestPMJ02FirmKYBStaffCatalogueReplacementRealProcess"),
    ("marketplace-service", "Retain buyer session and original listing, supply, occupancy, order, booking, reservation, price and payment references. Check both workspaces, availability race, out-of-order events, cancellation, compensation and evidence access.",
     "TestMarketplaceBusinessSupplyContractRealProcess TestOwnerFunctionalJourneyWithRealServices TestCombinedCheckoutRealProcess TestVendorRentalAndVerifiedReviewRealProcess"),
    (PROVIDER, "Preserve both prefixes, dual grants, approval chain, property/assets, jobs, stock, supply, evidence, accepted terms, beneficiary and private buyer references. Recheck direct and PM authority, revocation and recovery. See the dedicated map.",
     "TestManagedSupply TestVendorArtisanPublicRouteCompatibility TestPMJ10MaintenanceArtisanQuoteApprovalCompletionRealProcess TestVendorEmergencyAndRecurringRealProcess TestProviderPrivacyClosureRealProcess TestProviderReplayRealProcess"),
    ("professional-services-service", "Professional owns construction, BOQ, inspection, finding and certification. Recheck appointment, property scope, evidence consent, conflicts, grant and budget. Prevent self-certification.",
     "TestProfessionalAppointmentDueDiligence TestProfessionalVerifiedCredentialAppointmentFindingsCertificationAndDocuments TestPMJ11LandFitOutProfessionalRealProcess TestVendorArtisanPublicRouteCompatibility"),
    ("admin-service", "Preserve exact source case, actor, party scope, maker/checker, appeal and enforcement readback. Deny cross-workspace restrictions, direct financial writes and self-approval.",
     "TestAdminMakerCheckerDisputeRestrictionAppealAndRemedy TestPropertyManagerCasesDecidedAndEnforced TestFinancialPolicyAuthoringMakerCheckerActivationAndRevocation"),
    ("media-document-service", "Retain object owner/domain, classification, grant, READY scan, hold, expiry and audit. Reauthorize signed access. Deny revoked grants, foreign credentials and cross-workspace evidence.",
     "TestCaseEvidenceAccess TestSignedUploadScanAndDownload TestMetadataContractForVerificationService"),
    ("notification-service", "Preserve encrypted OTP, template, preference, recipient, membership, device, retry, dedupe and receipt. Deny delivery to removed staff or the wrong workspace.",
     "TestQueueAndDispatchLifecycle TestDuplicateCommandIsIdempotent TestPMJ17CommunicationContextAndNotificationDeliveryRealProcess TestOwnerAccountJourneyThroughGateway"),
    ("api-gateway", "Keep issuer, signed caller, actor, audience, alias, rate class and internal isolation. Recheck JWKS, replay, tracing, configuration, worker ownership, broker ACLs and image topology.",
     "TestBusinessCanonicalAndCompatibilityPolicies TestBusinessSupplyWebhookExplicitRegistrationAndInternalIsolation TestPMGatewayForgedTokensAndMassAssignmentRealProcess TestOwnerListenerCollision TestVendorArtisanAliasDelegation TestStagingBrokerPermissions TestCallBusinessSendsQueryAsQueryString"),
]
COMPATIBILITY = {
    OWNER: "TestOwnerDomainJourneyThroughGateway TestOwnerFunctionalJourneyWithRealServices TestRegistrationVerificationActivationAndEvent TestOwnerAccountJourneyThroughGateway",
    BUSINESS: "TestBusinessRegisteredRoutesMatchOpenAPIAndOfficialPostman TestBusinessAuthenticationHTTPGatewayBoundary TestCrossServiceTenantIsolationAndConcurrentInventory",
}


def guards(src):
    identities = dict(re.findall(r'(\w+)\s+Service\s*=\s*"([^"]+)"', src[REGISTRY]))
    guard = {}
    matcher = re.compile(r'r\.(Get|Post|Patch|Put|Delete)\("([^"]+)",')
    for file in ("commercial_channel_intake.go", "commercial_partner_contracts.go"):
        path = f"services/{BUSINESS}/internal/http/{file}"
        allowed = None
        for num, line in enumerate(src[path].splitlines(), 1):
            if "r.Use(serviceauth.RequireCaller(" in line:
                allowed = ", ".join(identities[x] for x in SERVICE.findall(line))
            if line.strip() == "})":
                allowed = None
            m = matcher.search(line)
            if allowed and m:
                guard[(BUSINESS, m[1].upper(), "/internal/v1/business-supply" + m[2])] = (allowed, f"{file}:{num}")
    for num, line in enumerate(src[VA_ROUTES].splitlines(), 1):
        m = matcher.search(line)
        if m and "onlyCallers(" in line:
            allowed = ", ".join(identities[x] for x in SERVICE.findall(line))
            guard[(PROVIDER, m[1].upper(), "/internal/v1" + m[2])] = (allowed, f"artisan.go:{num}")
    return guard


def owner_scope(path, op):
    # Candidate role families only. Use-case resource checks can be stricter.
    name = path.split("/")[4]
    if name in ("accounts", "admin") or name.startswith("ownership-") or op in ("moderateListing", "liftPropertyRestriction", "restrictProperty"):
        return "Admin actor"
    if name in ("project-authorizations", "professional-appointments"):
        return "Professional assignee"
    if name in ("maintenance-jobs", "maintenance", "procurement", "managed-supply"):
        return "Artisan assigned work or supply grant"
    if name == "resident-visits":
        return "Artisan with Marketplace resident"
    if name == "data-rooms":
        return "Marketplace or Professional grantee"
    if name in ("managed", "delegated-commands") or name.startswith("manager-"):
        return "Manager mandate plus capability"
    if op in ("internalGetListing", "internalPropertyPublicSummary"):
        return "Marketplace or Admin"
    if op.startswith(("customer", "internalReport", "internalListing")) or name == "resident-issues":
        return "Marketplace resident or buyer"
    raise ValueError(f"unmapped Owner scope: {path} {op}")


def candidate_test(component_name, path):
    groups = [
        (r"manager-|/managed/|delegated-commands", "TestDelegatedCommandsAgainstOwnerSource" if component_name == OWNER else "TestDelegatedCommandsAgainstBusinessSource"),
        (r"/auth/|/me/", "TestOwnerAccountJourneyThroughGateway" if component_name == OWNER else "TestBusinessAuthenticationHTTPGatewayBoundary"),
        (r"maintenance|provider-assignments", "TestPMJ10MaintenanceArtisanCollectionRealProcess" if component_name == OWNER else "TestPMJ10BusinessMaintenanceArtisanRealProcess"),
        (r"managed-supply|procurement|project-authorizations|/resident-visits", "TestVendorArtisanPublicRouteCompatibility"),
        (r"professional-appointments", "TestProfessionalAppointmentDueDiligence" if component_name == OWNER else "TestProfessionalVerifiedCredentialAppointmentFindingsCertificationAndDocuments"),
        (r"channel-|funnel-observations|guest-assertions", "TestMarketplaceBusinessSupplyContractRealProcess"),
    ]
    if component_name in COMPATIBILITY:
        for pattern, test in groups:
            if re.search(pattern, path):
                return test
        return COMPATIBILITY[component_name].split()[0]
    return next(tests.split()[0] for name, _, tests in OBLIGATIONS if name == component_name)


def service_name(path):
    name = Path(path).stem.removesuffix("-domain").removesuffix("-service")
    return {"payments": "payment-service", "media": "media-document-service", "notifications": "notification-service",
            "artisan": PROVIDER, "api-gateway": "api-gateway"}.get(name, name + "-service")


def target(receiver, path):
    if receiver in (OWNER, BUSINESS):
        scope = "personal" if receiver == OWNER else "business"
        src = "/api/v1/" if path.startswith("/api/v1/") else "/internal/v1/"
        if path.startswith(src):
            return src + "property-operations/" + scope + "/" + path[len(src):].split("/", 1)[1]
    return path


def contracts(src):
    guard = guards(src)
    business = {(x["method"], x["path"]): x for x in json.loads(src[BUSINESS_INVENTORY])["routes"]}
    operations = {}
    for file, text in src.items():
        if not re.fullmatch(r"contracts/(?:internal|public)/openapi/[^/]+\.yaml", file):
            continue
        doc = json.loads(text) if text.lstrip().startswith("{") else yaml.load(text, Loader=getattr(yaml, "CSafeLoader", yaml.SafeLoader))
        recv = service_name(file)
        for path, methods in doc["paths"].items():
            for method, operation in methods.items():
                if method not in METHODS:
                    continue
                method = method.upper()
                key = (recv, method, path)
                checked(key not in operations, key)
                op = operation.get("operationId", "")
                tokens = operation.get("security", doc.get("security", []))
                access = ", ".join(k for scheme in tokens for k in scheme) or "No declared bearer"
                role, link = guard.get(key, ("", ""))
                if recv == BUSINESS:
                    record = business.pop((method, path))
                    scope = record["capability"] or record["group"]
                    if role:
                        access = role
                        if scope.removeprefix("signed:").replace("|", ", ") != role:
                            access += f" (declared {scope})"
                    else:
                        access += " / " + scope
                    access += " + step-up" if record["step_up"] else ""
                    link = record["source"]
                elif recv == OWNER and path.startswith("/internal/"):
                    access = owner_scope(path, op)
                elif recv == "marketplace-service" and path.startswith("/internal/v1/business-supply"):
                    access = BUSINESS
                elif role:
                    access = role
                codes = ",".join(sorted(str(c) for c in operation["responses"] if str(c).startswith("2")))
                operations[key] = (target(recv, path), op or "—", access, link or "—", codes or "—", file)
    checked(not business, "Business OpenAPI and inventory differ")
    return operations


def broker_inventory(src):
    # Read permission names alone. No values of password directives or tokens.
    rules = collections.defaultdict(list)
    for section in re.split(r'(?m)^\s*user:\s*"', src[ACL])[1:]:
        principal, _, rest = section.partition('"')
        for stream, durable in re.findall(r'"\$JS\.API\.CONSUMER\.INFO\.([A-Z_]+)\.([^"]+)"', rest):
            if principal in COMPATIBILITY or stream in ("REALESTATE_OWNER", "REALESTATE_BUSINESS_OPERATIONS"):
                rules[principal].append((stream, durable))
    filters = collections.defaultdict(set)
    definitions = {}
    for file, text in src.items():
        if not file.startswith("services/") or not file.endswith(".go") or file.endswith("_test.go"):
            continue
        for match in re.finditer(r'(?m)^(?:const\s+|\s+)(\w*Consumer\w*)\s*=\s*"([a-z0-9-]+)"', text):
            definitions[match[2]] = (file, match[1])
    for pairs in rules.values():
        for stream, durable in pairs:
            if durable not in definitions:
                continue
            file, symbol = definitions[durable]
            text = src[file]
            if symbol == "OwnerConsumer":
                filters[durable].update(VERSION.findall(re.search(r'var OwnerEvents = \[\]string\{([^}]+)', text)[1]))
            elif symbol == "Consumer" and stream == "REALESTATE_BUSINESS_OPERATIONS":
                for subjects in re.findall(r'\.ConsumeBusiness\([^\n]+?\[\]string\{([^}]+)', text):
                    filters[durable].update("business." + x for x in VERSION.findall(subjects))
            elif symbol == "FanOutConsumer":
                filters[durable].update("business." + x for x in VERSION.findall(src[file.replace("fanout.go", "registry.go")]))
            elif symbol == "HistoryConsumer":
                filters[durable].update(["business.reservation.>", "business.hospitality.stay.>", "business.hospitality.folio.updated.v1"])
            elif symbol == "NotificationConsumer":
                filters[durable].add("business.notification.requested.v1")
            elif symbol in ("ConsumerVerification", "VerificationConsumer"):
                filters[durable].update("verification." + x + ".v1" for x in ("submitted", "processing", "manual_review_required", "verified", "rejected", "expired"))
            elif symbol == "ConsumerMedia":
                filters[durable].update(["media.ready.v1", "media.rejected.v1", "media.deleted.v1"])
            elif symbol.startswith("Consumer") and file.endswith("/consumers.go"):
                raw = re.search(symbol + r':\s*\{([^}]+)', text)
                filters[durable].update(x for x in VERSION.findall(raw[1]) if not x.startswith("payment."))
    return rules, definitions, filters


def event_map(src, lines):
    rules, definitions, filters = broker_inventory(src)
    lines += ["", "## Broker subscriptions", "",
              "Stream names and durable permissions come from `" + ACL + "`. "
              "Filter entries omit the deployment prefix. Review actual handlers and quarantine policy before moving leases. "
              "A permission alone cannot prove that a consumer is running. Preserve deduplication by durable and original event ID. "
              "The Owner finance handler accepts historical `payment.*` inputs but subscribes to `finance.*` only."]
    table(lines, "Principal", "Stream", "Durable", "Definition at source", "Filter inventory")
    for principal, entries in sorted(rules.items()):
        for stream, durable in sorted(entries):
            file, _ = definitions.get(durable, ("OPEN", ""))
            row(lines, principal, stream, durable, file, ", ".join(sorted(filters[durable])) or "OPEN")
    lines += ["", "## Source-owned events", "",
              "Retain the original topic, producer, semantic origin, event ID, aggregate, version and correlation through worker handover. "
              "Do not replay already processed events. Subjects below use the default prefix. An empty subscriber match means no mapped "
              "durable in the scanned ACLs and filters. A schema description can also name an external consumer or a readback service."]
    table(lines, "Producer", "Schema type", "Subject to retain", "Matching durable", "Regression candidate")
    counts = collections.Counter()
    for path, body in sorted(src.items()):
        if not path.startswith(("contracts/events/business/", "contracts/events/owners/")) or not path.endswith(".schema.json"):
            continue
        doc = json.loads(body)
        event = path.rsplit("/", 1)[1].removesuffix(".schema.json")
        producer = OWNER if "/owners/" in path else BUSINESS
        topic = event
        if producer == BUSINESS:
            topic = re.search(r"Canonical subject realestate\.([\w.]+\.v\d+)", doc["description"])[1]
        consumers = [name for name, subjects in filters.items() if topic in subjects or
                     any(x.endswith(".>") and topic.startswith(x[:-1]) for x in subjects)]
        counts[producer] += 1
        check = "TestOwnerConsumesRealProducerEvents" if producer == OWNER else "TestCrossServiceCertificationFlows"
        if "manager.assignment" in topic:
            check = "TestPMJ22EventResilienceAndWorkerRestartRealProcess"
        elif "maintenance" in topic:
            check = "TestPMJ10BusinessMaintenanceArtisanRealProcess" if producer == BUSINESS else "TestPMJ10MaintenanceArtisanCollectionRealProcess"
        elif "listing" in topic and producer == OWNER:
            check = "TestOwnerListingsOverRealJetStream"
        elif "professional_appointment" in topic:
            check = "TestOwnerEngagementsOverRealJetStream"
        row(lines, producer, event, "realestate." + topic, ", ".join(sorted(consumers)) or "—", check)
    checked(counts == {OWNER: 30, BUSINESS: 199}, counts)


def operation_map(src, sha, operations):
    lines = heading("Legacy API and event map", sha)
    lines += [
        "## Route interpretation", "",
        "Each operation is keyed by receiving service, method and path. The destination column is a proposed feature view. "
        "Common `/api/v1/property-operations/account`, `/workspaces` and `/properties` also need dedicated contracts and migration proof. "
        "A destination never authorizes a request. Unchanged paths keep their original receiver and authority. "
        "Related named tests are starting points for the regression run. They do not prove operation-level parity or negative coverage.", "",
        "Every `/api/v1/business/` operation also retains `/api/v1/business-operations/` with the identical suffix, handler and request key. "
        "The internal corporate path `/internal/v1/business-supply/` is shared in spelling with six Marketplace operations. Keep those "
        "six requests addressed to Marketplace. Keep Notification calls addressed to Notification. "
        "Keep JWKS origin-specific and restrict incoming business channel callbacks to the existing signed provider path.", "",
        "Business internal caller names come from `RequireCaller` groups, followed by contract metadata where different. "
        "Apply downstream actor, tenant and handler checks even where router guards admit multiple services. "
        "Owner labels identify the role family requiring verification against `internal/authz/property_rules.go` and live use cases. "
        "Provider caller lists come from `onlyCallers` where present. Other bearer labels come from OpenAPI and are not caller allowlists. "
        "Read each operation in the named source contract for the complete DTO, headers, paging, idempotency, errors and responses.", "",
        "## Contract files",
    ]
    table(lines, "Receiver", "Contract", "Operation count")
    for (receiver, file), n in sorted(collections.Counter((k[0], v[5]) for k, v in operations.items()).items()):
        row(lines, receiver, file, n)
    groups = collections.defaultdict(list)
    for (receiver, method, path), record in operations.items():
        if receiver not in COMPATIBILITY and not path.startswith("/internal/"):
            continue
        dest, op, access, link, codes, _ = record
        group = "internal" if path.startswith("/internal/") else "public and callbacks"
        groups[(receiver, group)].append((path, method, dest, op, access, link, codes, candidate_test(receiver, path)))
    for (receiver, group), entries in sorted(groups.items()):
        lines.append(f"\n## {runtime(receiver)} · {group} ({len(entries)})")
        table(lines, "Method", "Legacy route", "Destination", "Operation", "Authorization or caller family", "Source location", "2xx", "Regression candidate")
        for path, method, dest, op, access, link, codes, test in sorted(entries):
            row(lines, method, path, dest if dest != path else "Retain", op, access, link, codes, test)
    event_map(src, lines)
    return lines


def index_sites(src, paths, tests):
    # Output tracked file names, line numbers and uppercase setting identifiers.
    # Do not copy config values, JWTs, payloads or test fixtures.
    sites, settings, calls = {}, collections.defaultdict(set), {}
    call = re.compile(r'(?:\.(?:CallOwner|CallBusiness|Owner\.Do|Business\.Do)\(|\b(?:Owner|Business)Prefix\b|/internal/v1/(?:owner|business-supply)\b|platform\.(?:IndividualOwner|BusinessOperations)(?:Service)?\b)')
    for file, text in src.items():
        comp = component(file)
        groups = {}
        if file.endswith((".go", ".yaml", ".yml", ".sh", ".py", ".example", ".template", ".sample", ".conf", "Dockerfile")) and file not in tests:
            for name in set(CONFIG.findall(text)):
                if "_" in name and (comp in COMPATIBILITY or "BUSINESS" in name or "OWNER" in name or name.startswith("NATS_")):
                    settings[name].add(file)
        for tag, pattern in SITES.items():
            if pattern.search(file):
                groups[tag] = [0]
            if not pattern.search(text):
                continue
            marks = [n for n, line in enumerate(text.splitlines(), 1) if pattern.search(line)]
            if marks:
                groups.setdefault(tag, []).extend(marks)
        if groups:
            sites[file] = groups
        if file.endswith(".go") and file not in tests:
            hits = [n for n, line in enumerate(text.splitlines(), 1) if call.search(line) and not line.strip().startswith("//")]
            if hits:
                calls[file] = hits
    return {"paths_considered": len(paths), "scanned_files": len(src),
            "settings": {key: sorted(v) for key, v in settings.items()},
            "code_seams": calls, "references": sites,
            "named_tests": {k: v for k, v in tests.items() if v},
            "source_scripts": [p for p in paths if p.startswith(("scripts/contracts/", "scripts/payments/", "scripts/ci/", ".github/workflows/"))]}


def register(src, sha, operations, index):
    lines = heading("Cross-service integration register", sha)
    lines += [
        "[Route and event map](legacy-api-and-event-map.md) · [Provider regression map](vendor-artisan-regression-map.md) · "
        "[Source index](dependency-sites.json)", "",
        "## Identity and trust boundaries", "",
        "The baseline has 11 database services plus one gateway. The intended target has ten database services plus one gateway. "
        "Only the property authority changes ownership. Every alias must resolve to the original legal scope, actor and session, "
        "source object, version and command key. The same HTTP host must not collapse audiences. Keep original signing identities "
        "until both ends enforce a specific canonical source contract. Never accept a service identity just because an origin field was supplied.",
    ]
    table(lines, "Scope", "Legacy service JWT audience and producer", "Actor domain", "Public views", "Private receiver", "Target feature namespace")
    row(lines, "Individual", OWNER, "individual-owner", "/api/v1/owner", "/internal/v1/owner", "property-operations/personal")
    row(lines, "Organisation", BUSINESS, "business-operations", "/api/v1/business and /api/v1/business-operations", "/internal/v1/business-supply", "property-operations/business")
    row(lines, "Provider", runtime(PROVIDER), "artisan", "/api/v1/vendor-artisan and /api/v1/artisan", "/internal/v1/vendor-artisan and legacy service paths", "Unchanged")
    lines += [
        "", f"`{REGISTRY}` maps one actor domain per service. The inverse lookup cannot select both legal contexts under one runtime identity. "
        f"`{ROUTING}` enforces the route’s actor domain. Keep user-token revalidation, issuer, sensitive authentication policies, "
        "and webhook-only routes distinct. Internal calls bypass the public edge and verify signed service credentials. "
        "Namespace public verification keys by origin. Do not redirect both legacy issuers to an unqualified key set.", "",
        "`shared/go/domainkit/owner.go` sets the calling domain’s actor and clears the organisation when delegating. "
        "`shared/go/domainkit/business.go` clears the end-user actor and signs the organisation. Partner payloads carry the acting "
        "account where required. Preserve query encoding, attribution and idempotent retry of the original request. A 503 or unknown outcome "
        "requires readback and replay with the same key. Keep the receiver's application-level policy, including Owner manager grants in "
        "`internal/authz/property_rules.go` and Business handler checks following `RequireCaller`.", "",
        "`INDIVIDUAL_OWNER_SERVICE_URL` and `BUSINESS_OPERATIONS_SERVICE_URL` are transport settings. "
        "The inventory includes all receivers’ internal routes, even where an origin-specific caller is not statically known. "
        "Do not infer allowed callers from the route catalogue. Marketplace owns its six reverse Business supply calls. "
        "Notification, Media, Verification and Payment each retain their own audiences and authoritative state. "
        "The added consolidation fixture `shared/go/domainkit/property_operations_test.go` checks both legacy PM audiences at one URL "
        "in `TestPropertyOperationsLegacyOriginsOnOneUpstream`. Record results with the candidate SHA separately.", "",
        "## Counterpart work and regression assignments", "",
        "Each assignment requires positive and opposite-scope tests through both views, with old and migrated IDs, stale source revocation, "
        "lost responses, replay and readback. The named source tests locate existing evidence to rerun or extend. "
        "No target result is recorded. Source tests and their pinned files are indexed below.",
    ]
    table(lines, "Plan", "Receiver", "Obligation and negative cases", "Named regressions", "Result")
    required = set()
    for i, (name, duty, selected) in enumerate(OBLIGATIONS, 1):
        required.update(selected.split())
        row(lines, "6." + str(i), name, duty, ", ".join(selected.split()), "OPEN")
    for item in COMPATIBILITY.values():
        required.update(item.split())
    required.update(["TestOwnerConsumesRealProducerEvents", "TestCrossServiceCertificationFlows", "TestOwnerListingsOverRealJetStream",
                     "TestOwnerEngagementsOverRealJetStream"])
    table(lines, "Regression", "Source at baseline")
    for test in sorted(required):
        files = [p for p, names in index["named_tests"].items() if test in names]
        checked(files, test)
        row(lines, test, ", ".join(files))
    lines += [
        "", "## PM and Provider handoffs", "",
        "Use `services/property-manager-service/internal/delegation/{owner,business}.go` for mandate projections, "
        "`internal/commands/commands.go` for typed routing and `internal/fees/collection.go` for revenue readback. "
        "A projection can trigger a read. Authorization must bind live assignment, agreement, principal, firm, property/unit, permission "
        "version, capability, expiry, budget, approval hash and any revocation in the source transaction. Preserve the PM agreement "
        "and fee reference across aliases. A changed principal or revoked permission between quote and commit must deny the second step.", "",
        "The next table covers signed source entry points and explicitly allowlisted Provider routes. It excludes unrelated Provider internals, "
        "which remain in the full operation map. Keep accepted specification, maintenance, job, procurement, custody, invoice and project "
        "references, approver, workspace, source digest and version stable. For worker calls without a delegated user, require an exact "
        "source grant. A caller list alone never grants access to a property or an order.",
    ]
    table(lines, "Receiver", "Method and path", "Caller or source role", "Target", "Guard or operation")
    for (receiver, method, path), (dest, op, access, link, _, _) in sorted(operations.items()):
        if not path.startswith("/internal/"):
            continue
        if receiver == PROVIDER and (OWNER in access or BUSINESS in access or "managed-supply" in path):
            pass
        elif receiver in COMPATIBILITY and re.search("Artisan|Manager|Professional|artisan-service|property-manager-service|professional-services-service", access):
            pass
        else:
            continue
        row(lines, runtime(receiver), f"{method} {path}", access, dest if dest != path else "Retain", link if link != "—" else op)
    lines += [
        "", "## Worker, event and callback controls", "",
        "The [broker and schema tables](legacy-api-and-event-map.md#broker-subscriptions) pair producers and durable filters. "
        "Keep separate Owner and Business event namespaces and producer checks, including `business.*` and `business_operations.*`. "
        "Do not broaden staging broker permissions. Migrate unsent outbox rows, processed receipts, poison-event decisions, lease ownership "
        "and consumer watermarks together. Resume one worker per responsibility. Retain the original external delivery key and never "
        "resend a completed notification or payment because its source moved.", "",
        "Review Owner `internal/app/app.go` and `internal/usecases/catalog.go`, Business `internal/workers/runtime.go`, "
        "`shared/go/domainkit/upstream.go` and `business.go`. Reconcile callbacks by original recipient or signed resource, "
        "including CF Meet, Firebase, distribution channels, maps, smart locks, insurers, e-signature and accounting adapters. "
        "An adapter mention does not show activation or support. External configuration, live credentials and deployment are out of scope.",
    ]
    table(lines, "Receiver", "Registered operations", "Public, discovery and callback", "Internal", "Source tests", "Numbered migrations")
    for receiver in sorted({key[0] for key in operations}):
        rows = [path for name, _, path in operations if name == receiver]
        internal = sum(p.startswith("/internal/") for p in rows)
        names = [name for f, t in index["named_tests"].items() if component(f) == receiver for name in t]
        migrations = sorted(int(m[1]) for file in src if (m := re.match(f"services/{receiver}/migrations/" + r"(\d+)_.*\.sql$", file)))
        if receiver in (OWNER, BUSINESS, PROVIDER):
            checked(migrations == list(range(1, {OWNER: 41, BUSINESS: 58, PROVIDER: 208}[receiver] + 1)), receiver)
        row(lines, receiver, len(rows), len(rows) - internal, internal, len(names), len(migrations))
    lines += [
        "", "## Dependency discovery", "",
        f"Inspected {index['scanned_files']} tracked source, contract, template, test and documentation files from "
        f"{index['paths_considered']} entries. The [index](dependency-sites.json) lists paths and line numbers for personal and corporate "
        "aliases, typed literals, subjects, adapters, signing and deployment settings, scripts and Go tests. Zero denotes a path match. "
        "The scan reads the pinned Git blobs, excluding local environment files. No setting value is reported. "
        "Static matches include historical documentation and generated files. Dynamic route construction, runtime authorization, "
        "migration completeness and test execution still require independent verification.", "",
        "### Production Go references", "",
        "Numbers are source lines containing an origin-specific platform constant, signed call, prefix or internal path. "
        "Check the complete file for delegated helpers, generated dispatch and conditional policies.",
    ]
    table(lines, "Component", "File", "Code locations")
    for path, hits in sorted(index["code_seams"].items()):
        row(lines, component(path), path, ", ".join(map(str, hits)))
    lines += ["", "### Environment and configuration references", "",
              "Each entry is a candidate uppercase setting name. The complete file lists are in the index. "
              "Retire old image and database selectors only after migration, restore rehearsal and proof that no active writer uses them."]
    table(lines, "Setting", "Source components")
    for name, paths in sorted(index["settings"].items()):
        row(lines, name, ", ".join(sorted(set(map(component, paths)))))
    return lines


def alias_ledger(sha, operations):
    ledger, aliases, targets = [], set(), set()
    for (receiver, method, path), (dest, op, access, _, codes, file) in sorted(operations.items()):
        if receiver not in COMPATIBILITY:
            continue
        paths = [path]
        if path.startswith("/api/v1/business/"):
            paths.append(path.replace("/api/v1/business/", "/api/v1/business-operations/", 1))
        for alias in paths:
            pair = (receiver, method, alias)
            checked(pair not in aliases, pair)
            aliases.add(pair)
        canonical = (method, re.sub(r"\{[^}]+\}", "{}", dest))
        checked(canonical not in targets, canonical)
        targets.add(canonical)
        ledger.append({
            "source_service": receiver,
            "source_domain": receiver.removesuffix("-service"),
            "origin": "personal" if receiver == OWNER else "business",
            "method": method,
            "legacy_paths": paths,
            "feature_view": dest if dest != path else None,
            "disposition": "proposed_feature_alias" if dest != path else "retain_origin_specific_handler",
            "contract": file, "operation_id": op, "authorization_review": access, "response_2xx": codes.split(","),
            "regression_candidate": candidate_test(receiver, path), "status": "OPEN",
        })
    return {"source_sha": sha, "status": "BASELINE_PRESENT", "target_sha": None,
            "note": "The original receiver, method and primary path identify one logical operation. This ledger confers no caller permission.",
            "legacy_view_count": len(aliases), "operations": ledger}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--source", default=BASELINE)
    parser.add_argument("--check", action="store_true")
    args = parser.parse_args()
    src, paths = read_tree(args.source)
    tests = {k: TEST.findall(v) for k, v in src.items() if k.endswith("_test.go")}
    crosswalk, vendor = provider_map(src, args.source, tests)
    operations = contracts(src)
    routes = operation_map(src, args.source, operations)
    aliases = alias_ledger(args.source, operations)
    index = index_sites(src, paths, tests)
    index["source_sha"] = args.source
    report = register(src, args.source, operations, index)
    results = {
        "cross-service-integration-register.md": "\n".join(report) + "\n",
        "legacy-api-and-event-map.md": "\n".join(routes) + "\n",
        "legacy-origin-operations.json": lines_json(aliases),
        "dependency-sites.json": lines_json(index),
        "vendor-artisan-regression-map.md": "\n".join(vendor) + "\n",
        "vendor-artisan-regression-map.json": lines_json(crosswalk),
    }
    if not args.check:
        OUT.mkdir(exist_ok=True, parents=True)
    for name, value in results.items():
        path = OUT / name
        if args.check:
            checked(path.is_file() and path.read_text(encoding="utf-8") == value, f"out of date: {path}")
        else:
            path.write_text(value, encoding="utf-8", newline="\n")
    print(f"{args.source} | {len(operations)} operations | {len(aliases['operations'])} source operations | "
          f"{aliases['legacy_view_count']} legacy views | {len(crosswalk['rows'])} provider checks | "
          f"{crosswalk['named_test_count']} distinct test/file pairs | {len(index['references'])} reference files")


if __name__ == "__main__":
    main()
