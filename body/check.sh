#!/bin/bash
set -euo pipefail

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

# gofmt -l exits 0 whatever it finds; it has to be turned into a failure.
gofmt_check() {
  local bad
  bad=$(gofmt -l .)
  [ -z "$bad" ] && return 0
  echo "not gofmt'd:"
  echo "$bad"
  return 1
}

run "build" go build ./...
run "vet"   go vet ./...
run "fmt"   gofmt_check
run "unit"  python3 ../scripts/check_unit.py .

if command -v golangci-lint &>/dev/null; then
  run "lint" golangci-lint run ./...
fi

# hearing, sight and speaking are fakes in the tests (httptest MCP servers
# built with the SDK), each answering only the tools CONTRACT.md names. The
# streams are a real Redis: what crosses them is the point. A test skipped is
# a failure.
. ../scripts/test_services.sh
service redis BODY_TEST_REDIS_ADDR

run "test" python3 ../scripts/go_tests.py -race -count=1 ./...

echo ""
if [ "$FAIL" -gt 0 ]; then
  printf "%b\n" "$ERRORS"
  echo "FAIL ($PASS passed, $FAIL failed)"
  exit 1
fi
echo "OK ($PASS checks)"
