#!/usr/bin/env bash
# Regenerates the Professional Services contract inventory and everything
# rendered from it (OpenAPI, event schemas, Postman).
set -euo pipefail
root=$(cd "$(dirname "$0")/../.." && pwd)
out=$(mktemp)
(cd "$root/services/professional-services-service" && GOWORK=off go run ./cmd/contracts) >"$out"
mv "$out" "$root/contracts/registry/professional-services.json"
chmod 644 "$root/contracts/registry/professional-services.json"
python3 "$root/scripts/professional_services/client_operations.py"
python3 "$root/scripts/contracts/generate_domain_services.py"
