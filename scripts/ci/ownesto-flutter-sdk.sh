#!/usr/bin/env bash
# Retry just the SDK transfer. Leave failed clones in runner temp so no
# partial checkout can be restored by the dependency cache.
set -euo pipefail
: "${RUNNER_TEMP:?}" "${FLUTTER_RELEASE:?}" "${GITHUB_PATH:?}"
target="$RUNNER_TEMP/ownesto-flutter"
if [[ -e "$target" ]]; then
  echo "SDK target already exists" >&2
  exit 1
fi
for delay in 5 15 45 0; do
  checkout=$(mktemp -d "$RUNNER_TEMP/ownesto-sdk.XXXXXXXX")
  if git clone --quiet --depth 1 --branch "$FLUTTER_RELEASE" https://github.com/flutter/flutter.git "$checkout"; then
    head=$(git -C "$checkout" rev-parse --verify HEAD)
    release=$(git -C "$checkout" rev-parse --verify "refs/tags/${FLUTTER_RELEASE}^{commit}")
    [[ "$head" == "$release" && -x "$checkout/bin/flutter" ]] || exit 1
    mv "$checkout" "$target"
    echo "$target/bin" >> "$GITHUB_PATH"
    exit 0
  fi
  if [[ "$delay" == 0 ]]; then
    echo "Could not download Flutter $FLUTTER_RELEASE after four attempts" >&2
    exit 1
  fi
  echo "Flutter SDK transfer failed. Retrying in $delay seconds." >&2
  sleep "$delay"
done
