"""Check staging inputs offline. Optional argument is the Images digest artifact."""
import hashlib
from pathlib import Path
import re
import sys
from urllib.parse import urlsplit

import yaml


def require(ok, message):
    if not ok:
        raise SystemExit(message)


root = Path(__file__).resolve().parents[2]
docker = root / "infrastructure/docker"
stage = docker / "staging"
services = yaml.safe_load((stage / "docker-compose.yml").read_text(encoding="utf-8"))["services"]
env = (stage / ".env.example").read_text(encoding="utf-8")
# The source component and image move together. The broker identity and
# original JWT issuer stay stable for both generations of staging evidence.
candidates = [name for name in ("artisan-service", "vendor-artisan-service")
              if (root / "services" / name / "catalogue").is_dir()]
require(len(candidates) == 1, "expected exactly one provider catalogue")
provider = candidates[0]
images = set()
broker = (stage / "broker.conf").read_text(encoding="utf-8")
workers = set()
for name, service in services.items():
    if name != "api-gateway":
        require(not service.get("ports"), f"{name} must remain internal")
    if name in {"redis", "clamav", "nats"}:
        continue
    component, sep, version = service["image"].rsplit("/", 1)[-1].partition("@")
    if name in ("artisan-api", "artisan-worker", "artisan-migrate", "artisan-catalogue"):
        require(component == provider, f"source and image disagree for {name}")
    elif component in ("artisan-service", "vendor-artisan-service"):
        raise SystemExit(f"unexpected provider runtime {name}")
    var = component.upper().replace("-", "_") + "_DIGEST"
    require(sep and version.startswith("${" + var + ":?") and var + "=sha256:" in env,
            f"missing required digest for {component}")
    images.add(var)
    config = service["environment"]
    require(config.get("APP_ENV") == "staging" and service["read_only"], name)
    for k, v in config.items():
        if k.endswith("_URL") and v.startswith("http:"):
            require(urlsplit(v).hostname in services, f"{name} unknown endpoint {k}")
    for source in service.get("env_file", []):
        file = source["path"].split("/")[-1]
        require(source.get("required") and (docker / "service-env" / (file + ".example")).is_file(), file)
    if name.endswith("-worker"):
        identity = "artisan-service" if component == provider else component
        require(f'user: "{identity}"' in broker, f"missing broker account for {identity}")
        workers.add(component)
        for action in ("api", "migrate"):
            sibling = name.removesuffix("worker") + action
            require(services[sibling]["image"] == service["image"], sibling)
    if name in ("payment-api", "payment-worker"):
        for feature in ("COLLECTIONS", "CUSTODY", "TRANSFERS"):
            require(config.get("PAYMENT_LIVE_" + feature + "_ENABLED") == "false", feature)
    if name in ("notification-api", "notification-worker"):
        for channel in ("PUSH", "EMAIL", "SMS"):
            require(config.get("NOTIFY_" + channel + "_PROVIDER") == "disabled", channel)

source_only = sys.argv[1:] in ([], ["--property-operations-source"])
candidate = "--property-operations" in sys.argv or sys.argv[1:] == ["--property-operations-source"] or (
    source_only and "PROPERTY_OPERATIONS_SERVICE_DIGEST" in images)
if candidate:
    import provider_candidate
    if not source_only:
        require(len(sys.argv) == 4 and sys.argv[2] == "--property-operations", "Expected manifest, profile and SHA")
        provider_candidate.manifest(Path(sys.argv[1]).read_text(encoding="utf-8"), sys.argv[3])
    provider_candidate.layout(root)
    provider_candidate.compose(services, images, workers, broker, env)
else:
    require(len(sys.argv) <= 2 and len(images) == 12 and len(workers) == 11,
            "Expected legacy layout or supply consolidated artifact with --property-operations <exact SHA>")
gateway = services["api-gateway"]["environment"]
for alias in ("ARTISAN", "VENDOR_ARTISAN"):
    require(gateway["GATEWAY_UPSTREAM_" + alias + "_SERVICE_URL"] == "http://artisan-api:8080", alias)
for app in ("artisan-api", "artisan-worker"):
    require(services[app]["depends_on"]["artisan-catalogue"]["condition"] == "service_completed_successfully", app)
require(services["artisan-catalogue"]["image"] == services["artisan-api"]["image"], "catalogue image")
seed = root / "services" / provider / "catalogue/provider-taxonomy-1.1.0.json"
expected = seed.with_suffix(".sha256").read_text(encoding="utf-8").split()[0]
require(hashlib.sha256(seed.read_bytes()).hexdigest() == expected, "catalogue digest mismatch")

if not source_only:
    found = set()
    for line in Path(sys.argv[1]).read_text(encoding="utf-8").splitlines():
        if not line or line.startswith("#"):
            continue
        key, _, digest = line.partition("=")
        require(key in images and key not in found and re.fullmatch("sha256:[0-9a-f]{64}", digest),
                "invalid or duplicate digest entry")
        found.add(key)
    require(images == found, "incomplete image artifact")
    print("Validated eleven consolidated image references" if candidate else "Validated all twelve immutable image references")
print("Staging configuration and catalogue verified offline")
