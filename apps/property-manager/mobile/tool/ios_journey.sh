#!/usr/bin/env bash
# Run only on a disposable macOS runner. Use the same simulator as the sign-in check.
set -euo pipefail
export PM_TEST_EMULATOR="${1:?simulator UDID}"
export PM_REVIEW_DIR="$PWD/build/ios"
cd ../../..
export HOMEBREW_NO_AUTO_UPDATE=1
# Keep Xcode and the services on the same host. Never fall back to an
# unbounded source build when a runner image changes.
if [[ "$PM_TEST_EMULATOR" == prepare ]]; then
  [[ "$(uname -m)" == arm64 ]] || { echo "Use a native Apple Silicon runner"; exit 1; }
  for formula in postgresql@18 redis; do
    if ! brew list --versions "$formula" >/dev/null 2>&1; then
      brew install --force-bottle "$formula"
    fi
  done
  "$(brew --prefix postgresql@18)/bin/postgres" --version
  "$(brew --prefix redis)/bin/redis-server" --version
  exit 0
fi
export PATH="$(brew --prefix postgresql@18)/bin:$(brew --prefix redis)/bin:$PATH"
dir=$(mktemp -d /tmp/pm-native.XXXXXXXX)
cleanup() {
  if [[ -n "${redis_pid:-}" ]]; then kill "$redis_pid" || true; fi
  pg_ctl -D "$dir/db" -m fast stop || true
}
trap cleanup EXIT
initdb -U pmtest -A trust -E UTF8 --locale=C -D "$dir/db"
pg_ctl -D "$dir/db" -o "-h 127.0.0.1 -k $dir -p 55372" -l "$dir/service.log" -w start
redis-server --bind 127.0.0.1 --port 56527 --save "" --appendonly no --dir "$dir" > "$dir/redis.log" &
redis_pid=$!
export CF_TEST_POSTGRES_URL='postgres://pmtest@127.0.0.1:55372/postgres?sslmode=disable'
export CF_TEST_REDIS_ADDR=127.0.0.1:56527
export CF_E2E_PROPERTY_OPERATIONS=1 CF_REQUIRE_INTEGRATION=1 CF_E2E_DB_MAX_CONNS=3
go test -race -tags pmdevice -count=1 -timeout 35m -v ./tests/e2e -run '^TestPropertyManagerNativeJourney$'
test -s "$PM_REVIEW_DIR/pm-ios-dashboard.png"
test -s "$PM_REVIEW_DIR/pm-ios-listing.png"
