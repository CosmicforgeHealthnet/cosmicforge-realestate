#!/usr/bin/env bash
# Run only the three binaries from the exact image inspected by this matrix job.
set -euo pipefail
image="${1:?image reference required}"
work="$(mktemp -d)"
cid="$(docker create "$image")"
trap 'docker rm "$cid" >/dev/null' EXIT
for binary in migrate api worker; do
  docker cp "$cid:/app/$binary" "$work/$binary"
  test -x "$work/$binary"
  sha256sum "$work/$binary"
done
(cd shared/go && CGO_ENABLED=0 GOWORK=off GOTOOLCHAIN=local go build -mod=readonly -o "$work/nats-server" github.com/nats-io/nats-server/v2)

# Unpublished local test environment. The PG18 fixture verifies the major
# version, creates an isolated cluster and uses loopback sockets exclusively.
docker build --tag cf-property-smoke:local --file - "$work" <<'DOCKER'
FROM postgres:18-bookworm
RUN apt-get update && apt-get install -y --no-install-recommends python3-cryptography
COPY --chmod=0555 api worker migrate nats-server /fixture/
USER postgres
ENTRYPOINT ["python3", "-B", "-"]
DOCKER
docker run --rm --network none --cap-drop ALL --security-opt=no-new-privileges -i \
  -v "$PWD/scripts/operations/property_operations:/repo/scripts/operations/property_operations:ro" \
  -v "$PWD/scripts/database/business-operations-runtime-grants.sql:/repo/scripts/database/business-operations-runtime-grants.sql:ro" \
  -v "$PWD/archive/individual-owner-service:/repo/archive/individual-owner-service:ro" \
  -v "$PWD/archive/business-operations-service:/repo/archive/business-operations-service:ro" \
  -v "$PWD/services:/repo/services:ro" -w /repo/scripts/operations/property_operations \
  cf-property-smoke:local <<'PY'
from pathlib import Path
from process_fixture import exercise
from sandbox import isolated
paths = {name: Path("/fixture") / name for name in ("api", "worker", "migrate", "nats-server")}
with isolated("/usr/lib/postgresql/18/bin") as db, exercise(db, paths):
    pass
PY
