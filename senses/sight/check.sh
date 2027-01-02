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
run "unit"  python3 ../../scripts/check_unit.py .

if command -v golangci-lint &>/dev/null; then
  run "lint" golangci-lint run ./...
fi

# ffmpeg decodes the video (CONTRACT §4.1). Tests take it from PATH, as the
# image has it from its Dockerfile, with libx264, which the sending side of
# the tests uses. Without it the tests through real ffmpeg skip, and a test
# skipped is a failure: apt install ffmpeg.
run "test" python3 ../../scripts/go_tests.py -count=1 ./...

echo ""
if [ "$FAIL" -gt 0 ]; then
  printf "%b\n" "$ERRORS"
  echo "FAIL ($PASS passed, $FAIL failed)"
  exit 1
fi
echo "OK ($PASS checks)"
