"""Prepare the production settings for eleven certified images. Promotes nothing.

It takes the digest list that the Images workflow made for one staging commit, puts it
into the production settings and lets Docker Compose resolve the production stack
with it. It opens no registry, sets no tag and starts nothing; promote.yml stays the
only way to production and is closed.

    python scripts/ci/production_release.py image-digests.env <staging sha> [settings to write]
"""
import json
import pathlib
import re
import subprocess
import sys
import tempfile

import provider_candidate

ROOT = pathlib.Path(__file__).resolve().parents[2]
STACK = ROOT / "infrastructure/docker/production"
require = provider_candidate.require


def settings(text, images):
    """The example with the digests of the release; everything else waits for the operator."""
    for key, digest in images.items():
        text, n = re.subn(rf"(?m)^{key}=.*$", f"{key}={digest}", text)
        require(n == 1, f"{key} is not in the production example")
    left = re.findall(r"(?m)^([A-Z_]+_DIGEST)=sha256:$", text)
    require(not left, f"no digest for {left}")
    return text


def main(manifest, sha, target=None):
    images = provider_candidate.manifest(pathlib.Path(manifest).read_text(encoding="utf-8"), sha)
    subprocess.run([sys.executable, ROOT / "scripts/ci/production_stack.py", "--check"], check=True)
    text = settings((STACK / ".env.example").read_text(encoding="utf-8"), images)
    # Compose needs these two. The operator chooses them; here they only stand in.
    trial = text
    for name in ("REDIS_PASSWORD", "PROPERTY_OPERATIONS_CUTOVER_CONFIRMATION"):
        trial = re.sub(rf"(?m)^{name}=$", f"{name}=check-only", trial)
    with tempfile.TemporaryDirectory() as folder:
        file = pathlib.Path(folder) / "env"
        file.write_text(trial, encoding="utf-8")
        done = subprocess.run(["docker", "compose", "--env-file", file, "-f", STACK / "docker-compose.yml", "config", "--no-env-resolution", "--format", "json"],
                              capture_output=True, text=True)
    require(done.returncode == 0, f"the production stack does not resolve: {done.stderr}")
    used = {}
    for name, service in json.loads(done.stdout)["services"].items():
        component, at, digest = service["image"].rsplit("/", 1)[-1].partition("@")
        if "/cosmicforge-realestate/" not in service["image"]:
            continue
        key = component.upper().replace("-", "_") + "_DIGEST"
        require(at and images.get(key) == digest, f"{name} runs {service['image']}")
        require((service.get("environment") or {}).get("APP_ENV") == "production", f"{name} is not set to production")
        used[key] = digest
    require(used == images, "the stack does not use exactly the eleven images")
    if target:
        pathlib.Path(target).write_text(f"# Prepared from staging @ {sha}. Not promoted.\n" + text, encoding="utf-8")
    print(f"Production settings for {sha}: {len(used)} images, stack resolves. Nothing was promoted.")


if __name__ == "__main__":
    if len(sys.argv) not in (3, 4):
        raise SystemExit(__doc__)
    main(*sys.argv[1:])
