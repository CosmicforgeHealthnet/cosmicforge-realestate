"""Additional strict checks for a consolidated Property Operations staging revision."""
import hashlib
import json
from pathlib import PurePosixPath
import re

PROFILE = "property-operations"
HOST = "services/property-operations-service"
ORIGINS = {"services/individual-owner-service": HOST + "/origins/owner",
           "services/business-operations-service": HOST + "/origins/business"}
OWNERS = {
    "marketplace-service": "marketplace_db",
    "property-operations-service": "property_operations_db",
    "property-manager-service": "property_manager_db",
    "vendor-artisan-service": "artisan_db",
    "professional-services-service": "professional_services_db",
    "admin-service": "admin_db",
    "verification-service": "verification_db",
    "payment-service": "payment_db",
    "notification-service": "notification_db",
    "media-document-service": "media_document_db",
}
GATEWAY = "api-gateway"
IMAGES = {GATEWAY, *OWNERS}
DIGESTS = {name.upper().replace("-", "_") + "_DIGEST" for name in IMAGES}
MODULES = {"shared/go", "gateway/api-gateway", *("services/" + name for name in OWNERS)}
SUITES = ("manager", "ownesto", "platform", "professional", "provider")
CARRIER_PACKAGE = "services/vendor-artisan-service/internal/usecases"
CARRIER_TESTS = {"TestCarrierFixtureIsolation", "TestCarrierFixtureIsolationOfInsurer"}
LOGS = {f"backend-tests-{index}" for index in range(12)} | {"backend-tests-e2e-" + s for s in SUITES}
INPUTS = ("docs/architecture/DATABASE_OWNERSHIP.md", ".github/workflows/images.yml",
          ".github/workflows/backend.yml", ".github/workflows/security.yml")


def require(ok, message):
    if not ok:
        raise ValueError(message)


def suite_of(test):
    if test.startswith("TestOwnesto"):
        return "ownesto"
    if re.match(r"^Test(Vendor|Provider|CombinedCheckout)", test):
        return "provider"
    if re.match(r"^Test(PropertyManager|PMJ|PMGateway)", test):
        return "manager"
    return "professional" if test.startswith("TestProfessional") else "platform"


def manifest(text, sha):
    lines = text.splitlines()
    require(re.fullmatch(r"[a-f0-9]{40}", sha) and lines and lines.pop(0) == f"# staging @ {sha}",
            "Expected staging manifest at the exact reviewed SHA")
    images = {}
    for line in lines:
        key, sep, value = line.partition("=")
        require(key not in images and sep and re.fullmatch(r"sha256:[a-f0-9]{64}", value),
                "Malformed or duplicate digest")
        images[key] = value
    require(set(images) == DIGESTS, "Expected the exact eleven consolidated component keys")
    return images


def layout(root):
    """Read the actual deployment and workflow files. A proposal is never an input."""
    import yaml

    def matrix(name, job, key):
        data = yaml.safe_load((root / ".github/workflows" / (name + ".yml")).read_text(encoding="utf-8"))
        value = data["jobs"][job]["strategy"]["matrix"]
        require(set(value) == {key}, "Unsupported matrix axes or exclusions")
        return value[key]

    text = (root / INPUTS[0]).read_text(encoding="utf-8")
    rows = re.findall(r"^\|\s*([\w-]+)\s*\|\s*([\w-]+_db)\s*\|", text, re.M)
    require(len(rows) == 10 and dict(rows) == OWNERS, "Expected ten exact database owners")
    images = matrix("images", "build", "include")
    expected = {name: ("gateway/" if name == GATEWAY else "services/") + name + "/Dockerfile"
                for name in IMAGES}
    require(len(images) == 11 and {row["component"]: row["dockerfile"] for row in images} == expected,
            "Mixed or incorrect image build matrix")
    modules = matrix("backend", "test", "module")
    require(len(modules) == 12 and set(modules) == MODULES, "Mixed or incorrect backend module matrix")
    for wf, job in (("backend", "lint"), ("security", "govulncheck")):
        checks = matrix(wf, job, "module")
        require(len(checks) == 13 and set(checks) == MODULES | {"tests/e2e"}, "Incomplete module checks")
    require(sorted(matrix("backend", "processes", "suite")) == list(SUITES), "Expected all five process suites")
    processes = yaml.safe_load((root / ".github/workflows/backend.yml").read_text(encoding="utf-8"))["jobs"]["processes"]
    switch = "CF_E2E_PROPERTY_OPERATIONS"
    require(processes.get("env", {}).get(switch) == "1" and all(
        switch not in step.get("env", {}) and switch not in step.get("run", "")
        for step in processes.get("steps", [])), "Every process suite must select the consolidated fixture")
    return {"database_owners": dict(rows), "backend_modules": modules,
            "configuration_sha256": {name: hashlib.sha256((root / name).read_bytes()).hexdigest()
                                     for name in INPUTS + ("infrastructure/docker/staging/docker-compose.yml",)}}


def compose(services, images, workers, broker, env):
    require(images == DIGESTS and workers == set(OWNERS), "Mixed or incomplete staging topology")
    expected = {"artisan-catalogue": "vendor-artisan-service", GATEWAY: GATEWAY}
    units = {"vendor-artisan-service": "artisan", "media-document-service": "media"}
    for owner in OWNERS:
        prefix = units.get(owner, owner.removesuffix("-service"))
        for action in ("migrate", "api", "worker"):
            expected[prefix + "-" + action] = owner
    require(set(services) == set(expected) | {"nats", "redis", "clamav"}, "Unexpected staging runtime")
    for unit, name in expected.items():
        item = services[unit]
        require(item["image"].rsplit("/", 1)[-1].partition("@")[0] == name, "Wrong image on " + unit)
        require(set(item.get("depends_on", {})) <= set(services), "Unresolved dependency on " + unit)
    declared = re.findall(r"^([A-Z0-9_]+_DIGEST)=", env, re.M)
    require(len(declared) == len(DIGESTS) and set(declared) == DIGESTS, "Mixed staging digest inputs")
    upstream = services[GATEWAY]["environment"]
    require(upstream.get("GATEWAY_UPSTREAM_PROPERTY_OPERATIONS_SERVICE_URL") == "http://property-operations-api:8080"
            and not any("GATEWAY_UPSTREAM_" + name + "_SERVICE_URL" in upstream
                        for name in ("INDIVIDUAL_OWNER", "BUSINESS_OPERATIONS")), "Mixed gateway routing")
    users = re.findall(r'user:\s*"([\w-]+)"\s+password:\s*\$\w+', broker)
    for name in ("individual-owner-service", "business-operations-service", "property-operations-service"):
        require(users.count(name) == 1, "Missing or duplicate scoped broker identity " + name)
    require(services[GATEWAY].get("depends_on", {}).get("property-operations-api", {}).get("condition")
            == "service_healthy", "Gateway lacks the combined API readiness dependency")
    for mode in ("api", "worker", "migrate"):
        service = services["property-operations-" + mode]
        config = service["environment"]
        require(config.get("DATABASE_URL_FILE") and not any(k.startswith("PROPERTY_OPERATIONS_") and
                k.endswith(("DATABASE_URL", "DATABASE_URL_FILE")) for k in config),
                "Missing Property Operations database binding or present origin database override")
        if mode != "migrate":
            require(service.get("depends_on", {}).get("property-operations-migrate", {}).get("condition")
                    == "service_completed_successfully", "Origin runtime starts before migration")
    worker = services["property-operations-worker"]["environment"]
    urls = [worker.get(prefix + "NATS_URL_FILE") for prefix in
            ("", "PROPERTY_OPERATIONS_OWNER_", "PROPERTY_OPERATIONS_BUSINESS_")]
    require(all(urls) and len(set(urls)) == 3, "Missing or overlapping broker credential references")
    require(upstream.get("GATEWAY_PROPERTY_OPERATIONS_ROUTE_ORIGINS") == "true" and all(
        services["property-operations-" + mode]["environment"].get("PROPERTY_OPERATIONS_RUN_ORIGINS") == "true"
        for mode in ("api", "worker")), "Inactive projection cannot prove final origin routing")


def origin_source(path):
    for old, new in ORIGINS.items():
        if path.startswith(old + "/"):
            path = new + path[len(old):]
        if path.startswith(new + "/"):
            require(re.fullmatch(re.escape(new) + r"/tests/integration/[A-Za-z0-9_]+_test\.go", path),
                    "Expected the exact retained test file under its own origin")
            return path
    return path


# Pinned to 12ede77a2df4c784309bd038a1b513e91fbe387f. Hash sorted row
# identifiers and the 34 distinct mapped path#test pairs with LF separators.
ROW_IDS = {
    "requirements": "2e397f92a4328b5b5b23bbc1e240e51eb14a09f3434c65af373be18acdcab226",
    "journeys": "e19c641b64cf72be01a54e64fd0692b3ab9431e153bfaa743941cf31216a9b62",
    "legacy_v5": "9f4c29f4b54b50bdb3f695fa24946a0c682845ff29054924208c2943183ea79a",
}
RETAINED = "3ba6eb88404efb2e4fd7684176de36b8095d6d8a07dc422ea0c154abdc3bd3d6"


def fingerprint(entries):
    return hashlib.sha256("\n".join(sorted(entries)).encode()).hexdigest()


def verify_origins(matrix, read_source):
    """Require each mapped declaration on this revision, not just a matching test name."""
    files = {}
    mapped = set()
    for group, digest in ROW_IDS.items():
        rows = matrix[group]["rows"] if group == "legacy_v5" else matrix[group]
        require(fingerprint(r["id"] for r in rows) == digest, f"Provider {group} identifiers changed")
    rows = matrix["requirements"] + matrix["journeys"] + matrix["legacy_v5"]["rows"]
    for row in rows:
        for name, old in row.get("test_sources", {}).items():
            target = origin_source(old)
            if not any(target.startswith(prefix + "/") for prefix in ORIGINS.values()):
                continue
            mapped.add(target + "#" + name)
            if target not in files:
                files[target] = read_source(target)
            require(re.search(r"^func\s+" + re.escape(name) + r"\s*\(", files[target], re.M),
                    f"Missing {name} in retained source {target}")
    require(fingerprint(mapped) == RETAINED, "Retained Provider source declarations changed")
    return {f: hashlib.sha256(text.encode()).hexdigest() for f, text in files.items()}

def result_logs(folder, modules):
    expected = {name + "/test-results.jsonl" for name in LOGS}
    expected.update(f"backend-tests-e2e-{s}/{name}.jsonl" for s in SUITES for name in ("test-inventory", "calls"))
    actual = {p.relative_to(folder).as_posix() for p in folder.rglob("*") if p.is_file()}
    require(actual == expected and not any(p.is_symlink() for p in folder.rglob("*")),
            "Missing, extra, or misplaced backend evidence")
    require(len(modules) == 12 and set(modules) == MODULES, "Unexpected test modules")
    return {f"backend-tests-{index}": name for index, name in enumerate(modules)}


class LogAudit:
    """Bind each Go result to the module index from the reviewed workflow."""
    def __init__(self, folder, modules, repo):
        self.modules = result_logs(folder, modules)
        self.prefix = "github.com/" + repo + "/"
        self.process = set()
        self.inventory_hashes = {}
        self.starts, self.finishes = set(), set()
        self.passing_packages, self.tested = set(), set()
        self.started_packages = set()
        self.seen_packages = set()
        self.carrier_replay = False
        self.empty = set()
        self.observations = set()
        for suite in SUITES:
            path = folder / ("backend-tests-e2e-" + suite) / "test-inventory.jsonl"
            raw = path.read_bytes()
            self.inventory_hashes[path.relative_to(folder).as_posix()] = hashlib.sha256(raw).hexdigest()
            inventory = set()
            for line in raw.decode("utf-8-sig").splitlines():
                record = json.loads(line)
                name = record.get("Output", "").strip()
                if re.fullmatch(r"(?:Test|Fuzz|Example)\w*", name):
                    require(record["Package"] == self.prefix + "tests/e2e" and name not in inventory,
                            "Incorrect process inventory")
                    inventory.add(name)
            require(inventory and (not self.process or inventory == self.process),
                    "The process inventories must agree")
            self.process = inventory

    def observe(self, path, record):
        name = path.parent.name
        action, test = record["Action"], record.get("Test")
        require(action not in ("fail", "build-fail"), f"Failed action in {name}")
        # Go's build diagnostics use ImportPath and have no test result.
        if action == "build-output" and not test:
            return
        package = record.get("Package", "")
        module = self.modules.get(name, "tests/e2e")
        root = self.prefix + module
        require((package == root or package.startswith(root + "/"))
                and str(PurePosixPath(package)) == package and ".." not in package.split("/"),
                "Wrong package for " + name)
        key = name, package
        if not test:
            if action == "start":
                if key in self.seen_packages:
                    # Backend appends the build-tagged carrier checks in the same Go
                    # package after the ordinary, untagged Vendor test invocation.
                    require(package == self.prefix + CARRIER_PACKAGE and key in self.passing_packages
                            and key not in self.started_packages and not self.carrier_replay
                            and not any((package, name) in self.starts for name in CARRIER_TESTS), "Duplicate package records")
                    self.carrier_replay = True
                self.started_packages.add(key)
                self.seen_packages.add(key)
            elif action == "pass":
                require(key in self.started_packages, "Missing package start")
                self.started_packages.remove(key)
                self.passing_packages.add(key)
            elif action == "output" and "[no test files]" in record.get("Output", ""):
                self.empty.add(key)
            elif action == "skip":
                # go test -json emits a skip for packages with no tests.
                require(key in self.empty and key not in self.tested and key in self.started_packages,
                        "Skipped package without a no-test-files diagnostic")
                self.started_packages.remove(key)
            return
        require(key in self.started_packages and action != "skip", "Missing package start or skipped test")
        if self.carrier_replay and package == self.prefix + CARRIER_PACKAGE:
            require(test.split("/")[0] in CARRIER_TESTS, "Unexpected test in tagged carrier invocation")
        self.tested.add(key)
        case = package, test
        if action == "run":
            require(case not in self.starts, "Repeated test run")
            self.starts.add(case)
        elif action == "pass":
            require(case in self.starts and case not in self.finishes, "Missing test start or duplicate result")
            self.finishes.add(case)
            if module == "tests/e2e" and "/" not in test:
                require(name == "backend-tests-e2e-" + suite_of(test) and package == root, "Wrong process suite")
                self.observations.add(test)
        elif action == "output":
            require(case in self.starts and case not in self.finishes, "Unbound test observation")

    def verify(self):
        require(self.carrier_replay and {(self.prefix + CARRIER_PACKAGE, name) for name in CARRIER_TESTS} <= self.finishes,
                "Missing isolated tagged carrier invocation")
        require(not self.started_packages and self.tested <= self.passing_packages and self.starts == self.finishes,
                "Unfinished package or test")
        require(self.observations == self.process, "Incomplete process suite")
        require({log for log, _ in self.tested} == LOGS, "Missing passing tests")
        return self.inventory_hashes


def gaps(evidence):
    problems = []
    if (evidence.get("database_owners") != OWNERS or set(evidence.get("images", {})) != DIGESTS
            or set(evidence.get("backend_modules", [])) != MODULES or len(evidence.get("backend_modules", [])) != 12):
        problems.append("exact consolidated ownership, images and test module set")
    if set(evidence.get("passing_logs", [])) != LOGS:
        problems.append("twelve module and four process logs")
    expected = {f"{name}/test-results.jsonl" for name in LOGS}
    inventories = {f"backend-tests-e2e-{suite}/test-inventory.jsonl" for suite in SUITES}
    for key, names in (("test_logs_sha256", expected), ("test_inventories_sha256", inventories)):
        hashes = evidence.get(key, {})
        if set(hashes) != names or any(not re.fullmatch(r"[a-f0-9]{64}", digest) for digest in hashes.values()):
            problems.append(key)
    if not evidence.get("retained_sources_sha256") or evidence.get("staging_check", {}).get("result") != "pass":
        problems.append("candidate checker or retained sources")
    return problems
