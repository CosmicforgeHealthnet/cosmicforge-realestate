#!/usr/bin/env bash
# Retry downloads on a transient runner or CDN failure. Never retry a test.
set -euo pipefail
case "${1:-}" in android|ios) ;; *) exit 2 ;; esac
download() {
  local wait
  for wait in 5 15 45; do
    if "$@"; then return 0; fi
    echo "Dependency retrieval failed. Retrying in $wait seconds." >&2
    sleep "$wait"
  done
  "$@"
}
download flutter precache "--$1"
download flutter pub get --enforce-lockfile
