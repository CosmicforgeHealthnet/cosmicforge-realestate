#!/usr/bin/env bash
# Builds the binaries of the process suite once, for parts of the suite that
# run side by side: e2e-binaries.sh <dir>, then CF_E2E_BINARIES=<dir> go test.
# CF_E2E_NO_RACE=1 builds without the race detector, as the suite itself does.
set -euo pipefail
out="$(mkdir -p "$1" && cd "$1" && pwd)"
cd "$(dirname "$0")/../.."
race=(-race) cgo=1
if [[ "${CF_E2E_NO_RACE:-}" == 1 ]]; then race=() cgo=0; fi
export GOWORK=off CGO_ENABLED=$cgo
build() { # module, name of the component, commands
  local cmd
  for cmd in $3; do
    local tags=()
    # Only the isolated process stack links the carrier fixture.
    if [[ "$2" == artisan-service && "$cmd" != migrate ]]; then tags=(-tags=cf_carrier_e2e); fi
    (cd "$1" && go build "${race[@]}" "${tags[@]}" -o "$out/$2-$cmd" "./cmd/$cmd")
  done
}
build gateway/api-gateway api-gateway api
for name in verification media-document notification marketplace payment property-manager professional-services admin property-operations; do
  build "services/$name-service" "$name-service" "api worker migrate"
done
build services/vendor-artisan-service artisan-service "api worker migrate"
(cd tests/e2e && go test "${race[@]}" -c -o "$out/e2e.test" .)
