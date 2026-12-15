#!/bin/bash
# No code of ours beyond nginx's configuration, its njs key and a warm-up
# script: the checks are that nginx accepts what the image renders, that the
# script parses, that the key holds its tests under the image's own njs, that
# the manifest holds, and that the showcase's demo passes (it is small: a
# python fake and nginx, no engine).
set -euo pipefail
cd "$(dirname "$0")"

PASS=0
FAIL=0
ERRORS=""

run() {
  local label="$1"; shift
  if output=$("$@" 2>&1); then
    echo "  ✓ $label"
    PASS=$((PASS + 1))
  else
    echo "  ✗ $label"
    ERRORS="$ERRORS\n--- $label ---\n$output"
    FAIL=$((FAIL + 1))
  fi
}

export COMPOSE_PROJECT_NAME="tts-cache-check-$$" UNITS_TAG="check-$$"
compose() { docker compose -f showcase/compose.yaml "$@"; }
trap 'compose down -v --remove-orphans >/dev/null 2>&1 || true; docker image rm "units-engines-tts-cache:$UNITS_TAG" >/dev/null 2>&1 || true' EXIT

run "warm.sh parses" sh -n warm.sh
run "unit"  python3 ../../../scripts/check_unit.py .
run "build" compose build -q cache
run "key"   docker run --rm -v "$PWD:/u:ro" --entrypoint njs "units-engines-tts-cache:$UNITS_TAG" -p /u /u/key_test.js
run "config" compose run --rm --no-deps -e CACHE_UPSTREAM=http://127.0.0.1:9 --entrypoint sh cache -c '/docker-entrypoint.sh nginx -t'
run "demo"  compose up --exit-code-from demo

echo ""
if [ "$FAIL" -gt 0 ]; then
  printf "%b\n" "$ERRORS"
  echo "FAIL ($PASS passed, $FAIL failed)"
  exit 1
fi
echo "OK ($PASS checks)"
