"""The production stack is the staging stack with another name.

Production runs the exact images certified in staging, so its services,
accounts and limits are taken from the staging files and never edited by hand.
Live payment and delivery stay switched off here as they are in staging.

    python scripts/ci/production_stack.py            write the files
    python scripts/ci/production_stack.py --check    fail when they are out of date
"""
import pathlib
import sys

DOCKER = pathlib.Path(__file__).resolve().parents[2] / "infrastructure/docker"
HEAD = """# CosmicForge Real Estate — PRODUCTION deployment.
#
# Written by scripts/ci/production_stack.py from the staging stack. Edit that one.
#
# Images are referenced ONLY by immutable digest from GHCR. Production runs
# exactly the digests certified in staging and promoted by
# .github/workflows/promote.yml — it never rebuilds.
#
# verification-service refuses to start here with the sandbox provider. Live
# payment and message delivery stay off until each one is authorized.
"""
CHANGES = {
    "docker-compose.yml": [("name: cosmicforge-staging", "name: cosmicforge-production"), ("APP_ENV: staging", "APP_ENV: production"),
                           ("OTEL_TRACES_SAMPLER_RATIO:-0.2", "OTEL_TRACES_SAMPLER_RATIO:-0.1")],
    ".env.example": [("the STAGING deployment", "the PRODUCTION deployment"), ("OTEL_TRACES_SAMPLER_RATIO=0.2", "OTEL_TRACES_SAMPLER_RATIO=0.1"),
                     ("# Immutable image digests published by CI (images.yml summary / image-digests artifact).", "# Digests certified in staging and promoted by promote.yml — never a fresh build.")],
    "broker.conf": [("the staging secret store", "the production secret store")],
}


def render(name):
    text = (DOCKER / "staging" / name).read_text(encoding="utf-8")
    for old, new in CHANGES[name]:
        if old not in text:
            raise SystemExit(f"{name}: the staging file no longer has {old!r}")
        text = text.replace(old, new)
    if name == "docker-compose.yml":
        text = HEAD + text[text.index("#\n# Secrets are never committed."):]
        if "staging" in text[len(HEAD):].replace("certified in staging", ""):
            raise SystemExit("the staging file names staging in a new place")
    return text


stale = []
for name in CHANGES:
    path, text = DOCKER / "production" / name, render(name)
    if sys.argv[1:] != ["--check"]:
        path.write_text(text, encoding="utf-8")
    elif not path.is_file() or path.read_text(encoding="utf-8") != text:
        stale.append(name)
if stale:
    raise SystemExit("Run scripts/ci/production_stack.py; out of date: " + ", ".join(stale))
