"""Synthetic-only candidate records. Never publish or reuse these as release evidence."""
from collections import defaultdict
import json
from pathlib import Path
import re
import runpy
import tempfile
import unittest
from unittest.mock import patch

import yaml
if __package__:
    from . import provider_candidate as profile
else:
    import provider_candidate as profile

ROOT = Path(__file__).resolve().parents[2]
COLLECT = runpy.run_path(str(ROOT / "scripts/ci/provider-evidence.py"))
SHA = "1" * 40
GO = "github.com/" + COLLECT["REPO"] + "/"


class CandidateEvidenceTest(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name)
        self.images = "# staging @ " + SHA + "\n" + "".join(
            f"{key}=sha256:{index:064x}\n" for index, key in enumerate(sorted(profile.DIGESTS), 1))
        self.modules = sorted(profile.MODULES)
        self.layout = {"backend_modules": self.modules, "database_owners": profile.OWNERS}

    def test_default_and_candidate_reports_are_isolated(self):
        def fake(args, **kwargs):
            if args[:2] == ["gh", "api"]:
                return '{"workflow_runs":[]}'
            self.assertEqual(args[:2], ["git", "show"])
            revision, path = args[2].split(":", 1)
            self.assertEqual(revision, SHA)
            return (ROOT / path).read_text(encoding="utf-8").encode()

        with patch("subprocess.check_output", side_effect=fake), patch("builtins.print"):
            collect = COLLECT["collect"]
            self.assertEqual(collect(SHA, self.root), 1)
            legacy = self.root / (SHA + ".json")
            original = legacy.read_bytes()
            self.assertNotIn("profile", json.loads(original))
            self.assertEqual(collect(SHA, self.root, profile=profile.PROFILE), 2)
            result = json.loads((self.root / profile.PROFILE / legacy.name).read_bytes())
            self.assertEqual(result["profile"], profile.PROFILE)
            self.assertTrue(result["review_gaps"])
            self.assertEqual(legacy.read_bytes(), original)

    def test_digest_identity_and_revision(self):
        check = profile.manifest
        self.assertEqual(set(check(self.images, SHA)), profile.DIGESTS)
        for text in (self.images.replace(SHA, "2" * 40),
                     self.images.replace("PROPERTY_OPERATIONS_SERVICE", "BUSINESS_OPERATIONS_SERVICE"),
                     self.images + self.images.splitlines()[1], self.images.replace("sha256:", "mutable:")):
            with self.assertRaises(ValueError):
                check(text, SHA)

    def test_extra_legacy_owner_is_ineligible(self):
        # Keep the denial reproducible after the active deployment is consolidated.
        target = self.root / profile.INPUTS[0]
        target.parent.mkdir(parents=True)
        owners = {**profile.OWNERS, "individual-owner-service": "individual_owner_db"}
        target.write_text("".join(f"| {k} | {v} | internal |\n" for k, v in owners.items()), encoding="utf-8")
        with self.assertRaisesRegex(ValueError, "ten exact database owners"):
            profile.layout(self.root)

    def test_exact_workflows_and_ownership(self):
        def write(name, data):
            target = self.root / name
            target.parent.mkdir(parents=True, exist_ok=True)
            target.write_text(data, encoding="utf-8")
        def workflow(name, jobs):
            data = {job: {"strategy": {"matrix": value}} for job, value in jobs.items()}
            if "processes" in data:
                data["processes"]["env"] = {"CF_E2E_PROPERTY_OPERATIONS": "1"}
            write(".github/workflows/" + name + ".yml", yaml.safe_dump({"jobs": data}))
        owners = "".join(f"| {k} | {v} | internal |\n" for k,v in profile.OWNERS.items())
        write(profile.INPUTS[0], owners)
        write("infrastructure/docker/staging/docker-compose.yml", "services: {}")
        images = [{"component": Path(module).name, "dockerfile": module + "/Dockerfile"}
                  for module in self.modules if module != "shared/go"]
        workflow("images", {"build": {"include": images}})
        checked = {"module": self.modules + ["tests/e2e"]}
        workflow("security", {"govulncheck": checked})
        workflow("backend", {"test": {"module": self.modules}, "lint": checked,
                             "processes": {"suite": list(profile.SUITES)}})
        self.assertEqual(profile.layout(self.root)["backend_modules"], self.modules)
        workflow_path = self.root / ".github/workflows/backend.yml"
        source = workflow_path.read_text(encoding="utf-8")
        workflow_path.write_text(source.replace("CF_E2E_PROPERTY_OPERATIONS", "UNRELATED"), encoding="utf-8")
        with self.assertRaisesRegex(ValueError, "Every process suite"):
            profile.layout(self.root)
        workflow_path.write_text(source, encoding="utf-8")
        write(profile.INPUTS[0], owners.replace("property_operations_db", "individual_owner_db"))
        with self.assertRaises(ValueError):
            profile.layout(self.root)
        write(profile.INPUTS[0], owners)
        images[0]["component"] = "individual-owner-service"
        workflow("images", {"build": {"include": images}})
        with self.assertRaises(ValueError):
            profile.layout(self.root)

    def test_inactive_and_mixed_compose(self):
        services = {unit: {} for unit in ("redis", "nats", "clamav")}
        services["artisan-catalogue"] = {"image": "vendor-artisan-service@digest"}
        services["api-gateway"] = {"image": "api-gateway@digest", "environment": {
            "GATEWAY_UPSTREAM_PROPERTY_OPERATIONS_SERVICE_URL": "http://property-operations-api:8080",
            "GATEWAY_PROPERTY_OPERATIONS_ROUTE_ORIGINS": "true"}}
        for name in profile.OWNERS:
            prefix = {"vendor-artisan": "artisan", "media-document": "media"}.get(
                name[:-8], name[:-8])
            for role in ("api", "worker", "migrate"):
                services[prefix + "-" + role] = {"image": name + "@digest",
                    "environment": {"PROPERTY_OPERATIONS_RUN_ORIGINS":"true"}}
        services["api-gateway"]["depends_on"] = {"property-operations-api": {"condition": "service_healthy"}}
        for mode in ("api", "worker", "migrate"):
            service = services["property-operations-" + mode]
            service["environment"]["DATABASE_URL_FILE"] = "/run/secrets/test"
            if mode != "migrate":
                service["depends_on"] = {"property-operations-migrate": {"condition": "service_completed_successfully"}}
        worker = services["property-operations-worker"]["environment"]
        worker.update({"NATS_URL_FILE": "combined", "PROPERTY_OPERATIONS_OWNER_NATS_URL_FILE": "owner",
                       "PROPERTY_OPERATIONS_BUSINESS_NATS_URL_FILE": "business"})
        broker = '\n'.join('user: "' + name + '" password: $FIXTURE' for name in
                           ("individual-owner-service", "business-operations-service", "property-operations-service"))
        def verify():
            profile.compose(services, profile.DIGESTS, set(profile.OWNERS), broker, self.images)
        verify()
        worker["NATS_URL_FILE"] = "owner"
        with self.assertRaises(ValueError):
            verify()
        worker["NATS_URL_FILE"] = "combined"
        services["individual-owner-api"] = {"image": "individual-owner-service@digest"}
        with self.assertRaises(ValueError):
            verify()
        del services["individual-owner-api"]
        services["property-operations-worker"]["environment"]["PROPERTY_OPERATIONS_RUN_ORIGINS"] = "false"
        with self.assertRaises(ValueError):
            verify()

    def fixture(self):
        matrix = (ROOT / "docs/implementation/vendor-artisan-requirements-matrix.json").read_bytes()
        data = json.loads(matrix)
        named = defaultdict(set)
        self.source = {}
        for row in data["requirements"] + data["journeys"] + data["legacy_v5"]["rows"]:
            for name, old in row.get("test_sources", {}).items():
                target = profile.origin_source(old)
                named[Path(target).parent.as_posix()].add(name)
                self.source[target] = self.source.get(target, "") + f"func {name}(t *testing.T) {{}}\n"
        self.source["docs/implementation/vendor-artisan-requirements-matrix.json"] = matrix.decode()
        def write(log, name, records):
            p = self.root / log / name
            p.parent.mkdir(parents=True, exist_ok=True)
            p.write_text("".join(json.dumps(item) + "\n" for item in records), encoding="utf-8")
        output = {"TestMultiSellerCommitments": [
            "contention=stock requests=100 outcomes=map[200:1 409:99]",
            "role pause blocked 100 attempts (5 confirmed in flight) with no reservation or stock movement"],
            "TestCompanyFieldTeams": ["contention=crew requests=100 outcomes=map[201:1 409:99]"],
            "TestRentalReservationContention": ["contention=rental requests=100 outcomes=map[200:1 409:99]"],
            "TestVendorArtisanPublicRouteCompatibility": [
                f"outbox service={s}-service total=10 pending=0 dead=0" for s in
                ("artisan", "notification", "media-document", "verification", "admin")]}
        named["services/vendor-artisan-service/tests/integration"].update(set(output) - {"TestVendorArtisanPublicRouteCompatibility"})
        def results(package, tests):
            result = [{"Action": "start"}]
            for test in sorted(tests):
                result.append({"Action":"run", "Test":test})
                result.extend({"Action":"output", "Test":test, "Output":s} for s in output.get(test, []))
                result.append({"Action":"pass", "Test":test})
            result.append({"Action":"pass"})
            return [dict(row, Package=GO + package) for row in result]
        named[profile.CARRIER_PACKAGE] -= profile.CARRIER_TESTS
        named[profile.CARRIER_PACKAGE].add("TestOrdinaryVendorInvocation")
        for i, module in enumerate(self.modules):
            records = [r for p, names in named.items() if p == module or p.startswith(module + "/")
                       for r in results(p, names)]
            if module == "services/vendor-artisan-service":
                records += results(profile.CARRIER_PACKAGE, profile.CARRIER_TESTS)
                self.vendor = self.root / f"backend-tests-{i}" / "test-results.jsonl"
            write(f"backend-tests-{i}", "test-results.jsonl", records or results(module, {"TestFixture"}))
        named["tests/e2e"].update({"TestProfessionalRemoteOwnerRealProcess", "TestOwnestoAndroidSignInRealProcess", "TestOwnestoBrowserRegistrationRealProcess"})
        for suite in profile.SUITES:
            log = "backend-tests-e2e-" + suite
            write(log, "test-inventory.jsonl", [{"Package":GO+"tests/e2e", "Output":name}
                                                for name in sorted(named["tests/e2e"])])
            selected = {name for name in named["tests/e2e"] if profile.suite_of(name) == suite}
            write(log, "test-results.jsonl", results("tests/e2e", selected))
            write(log, "calls.jsonl", [])
        self.host = self.root / ("backend-tests-" + str(self.modules.index(profile.HOST))) / "test-results.jsonl"

    def review(self):
        def revision(args, **kwargs):
            self.assertEqual(args[:2], ["git", "show"])
            sha, path = args[2].split(":", 1)
            self.assertEqual(sha, SHA)
            return self.source[path].encode()
        check = {"result":"pass", "source":"scripts/ci/check-provider-staging.py"}
        with patch("subprocess.check_output", side_effect=revision):
            evidence = COLLECT["journey_results"](SHA, self.root, check, self.layout)
        return dict(evidence, profile=profile.PROFILE, five_gates_passed=True,
                    images=profile.manifest(self.images, SHA), staging_check=check, **self.layout)

    def test_review_preserves_all_rows_and_sources(self):
        self.fixture()
        evidence = self.review()
        gaps = COLLECT["review_gaps"]
        self.assertEqual(gaps(evidence), [])
        self.assertEqual(len(evidence["retained_sources_sha256"]), 18)
        for group in ("requirements", "journeys", "legacy_v5", "outboxes", "verified_load_scenarios"):
            self.assertTrue(gaps(dict(evidence, **{group: []})))
        self.assertTrue(gaps(dict(evidence, nonpassing_cases=1)))
        self.assertTrue(gaps(dict(evidence, test_logs_sha256={})))
        self.assertTrue(gaps(dict(evidence, outboxes=[dict(o, dead=1) for o in evidence["outboxes"]])))
        self.assertTrue(gaps(dict(evidence, verified_load_scenarios=["stock", "rental", "crew"])))
        self.assertTrue(gaps(dict(evidence, passing_logs=evidence["passing_logs"]+["backend-tests-12"])))

    def test_sources_logs_and_process_inventories_are_bound(self):
        self.fixture()
        text = self.host.read_text()
        self.host.write_text(text.replace("/origins/business/", "/origins/owner/"))
        with self.assertRaises(ValueError):
            self.review()
        self.host.write_text(text.replace("/origins/business/", "/origins/unrelated/"))
        self.assertTrue(COLLECT["review_gaps"](self.review()))
        duplicate = [json.loads(text.splitlines()[0]) | {"Action": action} for action in ("start", "pass")]
        for bad in (text + "".join(json.dumps(record) + "\n" for record in duplicate),
                    text.replace("/property-operations-service/origins/owner/", "/individual-owner-service/"),
                    text.replace('"Action": "pass"', '"Action": "skip"', 1), text + text,
                    "\n".join(text.splitlines()[:-1])):
            self.host.write_text(bad)
            with self.assertRaises(ValueError):
                self.review()
        self.host.write_text(text)
        tagged = self.vendor.read_text()
        self.vendor.write_text(tagged.replace("TestCarrierFixtureIsolationOfInsurer", "TestUnrelatedTag"))
        with self.assertRaises(ValueError):
            self.review()
        self.vendor.write_text(tagged)
        path = next(p for p in self.source if "/origins/owner/" in p)
        source, self.source[path] = self.source[path], "package integration"
        with self.assertRaises(ValueError):
            self.review()
        self.source[path] = source
        calls = self.root / "backend-tests-e2e-provider/calls.jsonl"
        calls.rename(calls.with_name("other.jsonl"))
        with self.assertRaises(ValueError):
            self.review()
        calls.with_name("other.jsonl").rename(calls)
        (self.root / "backend-tests-e2e-provider/test-inventory.jsonl").write_text("")
        with self.assertRaises(ValueError):
            self.review()
