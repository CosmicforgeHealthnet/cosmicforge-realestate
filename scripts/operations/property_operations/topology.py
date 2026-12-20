"""Review-only Property Operations projection. Never render executable Compose."""
import argparse
import copy
import json
from pathlib import Path
import re
from urllib.parse import urlsplit

import yaml

from catalogue import ROOT, DOCS, file_hash

DOCKER = ROOT / "infrastructure/docker"
STAGE = DOCKER / "staging"
OUTPUT = DOCS / "staging-candidate.v1.json"
PO = "property-operations-service"
API = "http://property-operations-api:8080"
GATEWAY = "api-gateway"
RETIRED = {"business-operations-service": "business_operations_db",
           "individual-owner-service": "individual_owner_db"}
FINAL = {
    "marketplace-service": "marketplace_db",
    PO: "property_operations_db",
    "property-manager-service": "property_manager_db",
    "vendor-artisan-service": "artisan_db",
    "professional-services-service": "professional_services_db",
    "admin-service": "admin_db",
    "verification-service": "verification_db",
    "payment-service": "payment_db",
    "notification-service": "notification_db",
    "media-document-service": "media_document_db",
}
INFRASTRUCTURE = {"nats", "redis", "clamav"}
FINAL_IMAGES = {GATEWAY, *FINAL}
ADDRESSES = {"GATEWAY_UPSTREAM_INDIVIDUAL_OWNER_SERVICE_URL", "GATEWAY_UPSTREAM_BUSINESS_OPERATIONS_SERVICE_URL"}
ORIGIN_FLAGS = ("GATEWAY_PROPERTY_OPERATIONS_ROUTE_ORIGINS", "PROPERTY_OPERATIONS_RUN_ORIGINS")
PO_GATEWAY = "GATEWAY_UPSTREAM_PROPERTY_OPERATIONS_SERVICE_URL"


def require(ok, message):
    if not ok:
        raise ValueError(message)


def image_key(name):
    return name.upper().replace("-", "_") + "_DIGEST"


def component(entry):
    name, sep, version = entry["image"].rsplit("/", 1)[-1].partition("@")
    require(sep and version.startswith("$" + "{" + image_key(name) + ":?"), "missing immutable digest input")
    return name


def candidate_artifact(text, sha):
    """Check proposed artifact shape only. No run lookup, approval or promotion."""
    lines = text.splitlines()
    require(re.fullmatch(r"[a-f0-9]{40}", sha) and lines and lines.pop(0) == f"# staging @ {sha}",
            "expected exact staging SHA header")
    keys = set()
    for line in lines:
        key, sep, value = line.partition("=")
        require(key not in keys and sep and re.fullmatch("sha256:[0-9a-f]{64}", value),
                "malformed or duplicate digest")
        keys.add(key)
    require(keys == {image_key(name) for name in FINAL_IMAGES}, "expected exact final component names")


def identities():
    source = (ROOT / "docs/architecture/DATABASE_OWNERSHIP.md").read_text(encoding="utf-8")
    rows = re.findall(r"^\| ([a-z-]+-service) \| ([a-z_]+_db) \|", source, re.M)
    origins = {**{k: v for k, v in FINAL.items() if k != PO}, **RETIRED}
    require(len(rows) == len(origins) and dict(rows) == origins, "active database ownership needs review")
    for name in RETIRED:
        del origins[name]
    origins[PO] = "property_operations_db"
    require(origins == FINAL and len(set(origins.values())) == 10, "wrong final ownership map")
    return origins


def acl_plan():
    text = (STAGE / "broker.conf").read_text(encoding="utf-8")
    accounts = re.findall(r'user:\s*"([\w-]+)"\s+password:\s*\$(\w+)', text)
    expected = (FINAL_IMAGES | set(RETIRED)) - {GATEWAY, PO, "vendor-artisan-service"} | {"artisan-service"}
    require(len(accounts) == len(expected) and set(dict(accounts)) == expected, "broker identity mismatch")
    registry = (DOCKER / "service-env/broker.env.example").read_text(encoding="utf-8")
    for user, variable in accounts:
        require(variable + "=" in registry and f'"_INBOX.{user}-worker.>"' in text,
                f"missing password reference or reply scope for {user}")
    return {
        "retain_existing_acl_sha256": file_hash(STAGE / "broker.conf"),
        "retain_broker_variables": dict(accounts),
        "origin_logins": {"PROPERTY_OPERATIONS_OWNER_NATS_URL_FILE": "individual-owner-service",
                          "PROPERTY_OPERATIONS_BUSINESS_NATS_URL_FILE": "business-operations-service"},
        "additional_user": {
            "user": PO, "password_ref": "NATS_PROPERTY_OPERATIONS_PASSWORD",
            "subscribe": ["_INBOX.property-operations-service-worker.>"],
            "publish": ["realestate.property_operations.>", "$JS.API.INFO",
                        "$JS.API.STREAM.CREATE.REALESTATE_PROPERTY_OPERATIONS",
                        "$JS.API.STREAM.UPDATE.REALESTATE_PROPERTY_OPERATIONS",
                        "$JS.API.STREAM.INFO.REALESTATE_PROPERTY_OPERATIONS"]},
    }


def private_inputs(mode):
    # Names only. Scoped origin loaders reject shadow database URLs.
    names = ["DATABASE_URL_FILE"]
    if mode == "migrate":
        return names
    identity = ["SERVICE_AUTH_KEY_ID", "SERVICE_AUTH_PRIVATE_KEY_FILE", "SERVICE_AUTH_TRUSTED_KEYS_FILE"]
    owner = ["OWNER_ACCESS_TOKEN_KEY_ID", "OWNER_ACCESS_TOKEN_PRIVATE_KEY_FILE", "OWNER_CODE_PEPPER_FILE",
             "OWNER_MFA_ENCRYPTION_KEY_ID", "OWNER_MFA_ENCRYPTION_KEY_FILE"]
    business = ["BUSINESS_MFA_KEY_ID", "BUSINESS_MFA_KEY_FILE"]
    if mode == "api":
        names += ["USER_TOKEN_KEY_ID", "USER_TOKEN_PRIVATE_KEY_FILE", "PROPERTY_OPERATIONS_ORIGIN_TRUSTED_ISSUERS_FILE"]
        business += ["BUSINESS_ACCESS_KEY_ID", "BUSINESS_ACCESS_PRIVATE_KEY_FILE", "BUSINESS_CODE_PEPPER_FILE"]
    else:
        names += ["NATS_URL_FILE"]
        owner += ["NATS_URL_FILE"]
        business += ["NATS_URL_FILE"]
    return sorted(names + identity +
                  ["PROPERTY_OPERATIONS_OWNER_" + x for x in owner + identity] +
                  ["PROPERTY_OPERATIONS_BUSINESS_" + x for x in business + identity])


def project(source):
    services = copy.deepcopy(source)
    remove = []
    changes = {}
    gateway = services[GATEWAY]
    replacements = {}
    for unit, item in source.items():
        if unit in INFRASTRUCTURE:
            continue
        if component(item) in RETIRED:
            remove.append(unit)
            del services[unit]
            continue
        for key, url in item.get("environment", {}).items():
            if not key.endswith("_URL") or not isinstance(url, str):
                continue
            if urlsplit(url).hostname in ("individual-owner-api", "business-operations-api"):
                if unit == GATEWAY:
                    del gateway["environment"][key]
                else:
                    services[unit]["environment"][key] = API
                    changes.setdefault(unit, {})[key] = API
    require(set(remove) == {name.removesuffix("-service") + "-" + suffix
                            for name in RETIRED for suffix in ("api", "worker", "migrate")},
            "unexpected source runtime set")
    for name in ("business-operations-api", "individual-owner-api"):
        del gateway["depends_on"][name]
    gateway["depends_on"]["property-operations-api"] = {"condition": "service_healthy"}
    gateway["environment"][PO_GATEWAY] = API
    gateway["environment"][ORIGIN_FLAGS[0]] = "false"
    for mode in ("api", "worker", "migrate"):
        unit = "property-operations-" + mode
        model = source["business-operations-" + mode]
        item = copy.deepcopy(model)
        item["image"] = model["image"].replace("business-operations-service", PO).replace(
            image_key("business-operations-service"), image_key(PO))
        item.pop("volumes", None)
        item.pop("env_file", None)
        bindings = {"APP_ENV": "staging"}
        if mode != "migrate":
            allowed = {"APP_ENV", "HTTP_ADDR", "LOG_LEVEL", "NATS_SUBJECT_PREFIX", "OTEL_TRACES_SAMPLER_RATIO"}
            bindings.update({key: value for key, value in model["environment"].items() if key in allowed})
            bindings[ORIGIN_FLAGS[1]] = "false"
            for origin, legacy in [("BUSINESS", "business-operations-"), ("OWNER", "individual-owner-")]:
                prefix = "PROPERTY_OPERATIONS_" + origin + "_"
                for key, url in source[legacy + mode]["environment"].items():
                    if key.endswith("_URL") and isinstance(url, str) and url.startswith("http://"):
                        bindings[prefix + key] = url
                bindings[prefix + "VERIFICATION_SERVICE_URL"] = "http://verification-api:8080"
                bindings[prefix + "NOTIFICATION_SERVICE_URL"] = "http://notification-api:8080"
            item["depends_on"] = {"property-operations-migrate": {"condition": "service_completed_successfully"}}
            if mode == "worker":
                item["depends_on"]["nats"] = {"condition": "service_healthy"}
            item["healthcheck"] = {"test": ["CMD", "/app/" + mode, "healthcheck"]}
        item["environment"] = bindings
        services[unit] = item
        replacements[unit] = {
            "inherits_hardening_from": "business-operations-" + mode,
            "image": item["image"], "command": item["command"],
            "private_input_names": private_inputs(mode), "environment": bindings,
            "historical_key_ring_inputs": [] if mode == "migrate" else [
                "PROPERTY_OPERATIONS_OWNER_OWNER_ACCESS_TOKEN_RETIRED_KEYS_FILE",
                "PROPERTY_OPERATIONS_OWNER_OWNER_MFA_RETIRED_KEYS_FILE",
                "PROPERTY_OPERATIONS_BUSINESS_BUSINESS_MFA_RETIRED_KEYS_FILE",
                *(["PROPERTY_OPERATIONS_BUSINESS_BUSINESS_ACCESS_RETIRED_KEYS_FILE"] if mode == "api" else []),
            ],
            "requires": item.get("depends_on", {}), "healthcheck": item.get("healthcheck", {}),
            "database": FINAL[PO], "enabled": False,
        }
    patch = {
        "remove_units_after_retirement": sorted(remove),
        "planned_gateway": {"remove_inputs": sorted(ADDRESSES), "set": {PO_GATEWAY: API, ORIGIN_FLAGS[0]: "false"},
                            "requires": gateway["depends_on"]},
        "planned_internal_aliases": changes,
        "planned_units": replacements,
    }
    return services, patch


def validate(services):
    images = {}
    workers = {}
    for unit, item in services.items():
        require(unit == GATEWAY or not item.get("ports"), f"unexpected external port in {unit}")
        require(set(item.get("depends_on", {})) <= set(services), "unresolved dependency")
        if unit in INFRASTRUCTURE:
            continue
        name = component(item)
        images[name] = image_key(name)
        env = item["environment"]
        require(env["APP_ENV"] == "staging" and item["read_only"], "missing service isolation")
        for key, value in env.items():
            if key.endswith("_URL") and value.startswith("http:"):
                address = urlsplit(value)
                require(address.hostname in services and address.username is None, "unsafe service endpoint")
        if unit.endswith("-worker"):
            require(name not in workers, "duplicate worker")
            workers[name] = unit
            for other in ("api", "migrate"):
                require(services[unit.removesuffix("worker") + other]["image"] == item["image"], "image drift")
        if unit in ("payment-api", "payment-worker"):
            for feature in ("COLLECTIONS", "CUSTODY", "TRANSFERS"):
                require(env["PAYMENT_LIVE_" + feature + "_ENABLED"] == "false", "external payment flag")
        if unit in ("notification-api", "notification-worker"):
            for feature in ("PUSH", "EMAIL", "SMS"):
                require(env["NOTIFY_" + feature + "_PROVIDER"] == "disabled", "external notification flag")
        if name == PO and not unit.endswith("-migrate"):
            require(env[ORIGIN_FLAGS[1]] == "false", "origin worker switch must remain off")
    require(set(images) == FINAL_IMAGES and len(images) == 11, "expected exact 11 final images")
    require(set(workers) == set(FINAL) and len(workers) == 10, "expected exact 10 final workers")
    env = services[GATEWAY]["environment"]
    require(env[ORIGIN_FLAGS[0]] == "false" and not ADDRESSES.intersection(env)
            and env[PO_GATEWAY] == API, "mixed or enabled gateway routes")
    for alias in ("ARTISAN", "VENDOR_ARTISAN"):
        require(env["GATEWAY_UPSTREAM_" + alias + "_SERVICE_URL"] == "http://artisan-api:8080", "provider route drift")
    for unit in ("artisan-api", "artisan-worker"):
        require(services[unit]["image"] == services["artisan-catalogue"]["image"] and
                services[unit]["depends_on"]["artisan-catalogue"]["condition"] == "service_completed_successfully",
                "provider catalogue readiness regression")
    return images, workers


def workflow_plan():
    def matrix(name, job, key):
        path = ROOT / ".github/workflows" / (name + ".yml")
        workflow = yaml.safe_load(path.read_text(encoding="utf-8"))
        return workflow["jobs"][job]["strategy"]["matrix"][key]

    images = matrix("images", "build", "include")
    current = FINAL_IMAGES | set(RETIRED)
    require(len(images) == len(current) and {d["component"] for d in images} == current,
            "mixed image inventory changed")
    for item in images:
        name = item["component"]
        expected = "gateway/api-gateway" if name == GATEWAY else "services/" + name
        require(item["dockerfile"] == expected + "/Dockerfile", "image and source mismatch")
    checks = matrix("backend", "test", "module")
    suites = matrix("backend", "processes", "suite")
    require({"shared/go", "gateway/api-gateway", *("services/" + x for x in current - {GATEWAY})}
            == set(checks) and len(checks) == len(current) + 1, "test module inventory changed")
    for workflow, job in [("backend", "lint"), ("security", "govulncheck")]:
        modules = matrix(workflow, job, "module")
        require(set(modules) == set(checks) | {"tests/e2e"} and len(modules) == len(checks) + 1,
                "lint or security scope mismatch")
    require(sorted(suites) == ["platform", "provider"], "real-process inventory changed")
    projected = [m for m in checks if m.removeprefix("services/") not in RETIRED]
    return {"mixed_images": sorted(current), "mixed_release_allowed": False,
            "projected_image_sources": [d for d in images if d["component"] in FINAL_IMAGES],
            "projected_artifacts": {**{f"backend-tests-{index}": name for index, name in enumerate(projected)},
                                    **{f"backend-tests-e2e-{suite}": suite for suite in suites}}}


def pending_inputs(source):
    compose = STAGE / "property-operations.pending.yml"
    pending = yaml.safe_load(compose.read_text(encoding="utf-8"))["services"]
    modes = ("api", "worker", "migrate")
    require(set(pending) == {"property-operations-" + mode for mode in modes},
            "pending template has unexpected services")
    inputs = [compose]
    urls = []
    for mode in modes:
        name = "property-operations-" + mode
        unit = pending[name]
        require(component(unit) == PO and not unit.get("ports"), f"{name}: require digest and no public port")
        require(unit["command"] == ["/app/" + mode] + (["up"] if mode == "migrate" else []),
                f"{name}: unexpected entry command")
        require(unit["environment"]["APP_ENV"] == "staging" and
                (mode == "migrate" or unit["environment"].get(ORIGIN_FLAGS[1]) == "false"),
                f"{name}: unexpected environment or enabled origin runtime")
        path = DOCKER / "service-env" / (name + ".env.example")
        pairs = [line.split("=", 1) for line in path.read_text(encoding="utf-8").splitlines()
                 if line and not line.startswith("#")]
        env = dict(pairs)
        require(len(env) == len(pairs) and set(private_inputs(mode)).issubset(env),
                f"{name}: missing or duplicate template settings")
        require(mode == "migrate" or env.get(ORIGIN_FLAGS[1]) == "false",
                f"{name}: origins must default to disabled")
        for key, value in env.items():
            if key.endswith("_FILE"):
                require(value.startswith("/run/secrets/property-operations/"),
                        f"{name}: secret file outside the private mount")
            elif key.endswith("_URL"):
                endpoint = urlsplit(value)
                require(endpoint.scheme == "http" and endpoint.hostname in source and
                        endpoint.port == 8080 and endpoint.username is None and
                        not (endpoint.path or endpoint.query or endpoint.fragment),
                        f"{name}: unexpected source service endpoint")
        urls.append(env["DATABASE_URL_FILE"])
        inputs.append(path)
    require(len(set(urls)) == len(modes), "runtime and migration database credentials must be distinct")
    return {path.relative_to(ROOT).as_posix(): file_hash(path) for path in inputs}


def proposal():
    source = yaml.safe_load((STAGE / "docker-compose.yml").read_text(encoding="utf-8"))["services"]
    services, patch = project(source)
    images, workers = validate(services)
    return {
        "format": 1, "state": "REVIEW_ONLY", "activated": False, "executable": False,
        "current_compose_sha256": file_hash(STAGE / "docker-compose.yml"),
        "current_env_template_sha256": file_hash(STAGE / ".env.example"),
        "pending_template_sha256": pending_inputs(source),
        "required_final_digest_keys": images, "final_database_owners": identities(), "final_workers": workers,
        "acl": acl_plan(), "overlay": patch, "evidence_plan": workflow_plan(),
        "retire_digest_keys": sorted(image_key(x) for x in RETIRED),
        "required_gateway_issuers": [PO, *sorted(RETIRED)],
        "preserved_webhook_alias": "business-channels=business-operations-service",
    }


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--write", action="store_true", help="refresh the review file only")
    parser.add_argument("--manifest", type=Path, help="check the shape of an OFFLINE proposed final manifest")
    parser.add_argument("--sha")
    args = parser.parse_args()
    if bool(args.manifest) != bool(args.sha):
        parser.error("--manifest and --sha are a pair")
    result = json.dumps(proposal(), indent=2, sort_keys=True) + "\n"
    if args.write:
        OUTPUT.write_text(result, encoding="utf-8", newline="\n")
    else:
        require(OUTPUT.read_text(encoding="utf-8") == result, "candidate overlay is stale")
    if args.manifest:
        candidate_artifact(args.manifest.read_text(encoding="utf-8"), args.sha)
    print("Review only. Projected 11 exact components, 10 database owners and 10 workers. Activation disabled.")


if __name__ == "__main__":
    main()
