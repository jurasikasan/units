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
run "unit"  python3 ../../../scripts/check_unit.py .

if command -v golangci-lint &>/dev/null; then
  run "lint" golangci-lint run ./...
fi

if find . -name "*_test.go" | grep -q .; then
  run "test" go test -count=1 ./...
fi

# The whole way, in the showcase's compose: a sip_phone dials a far end
# playing a synthetic leg, the capture beside the phone stores the call in
# artifact_store and says so; demo.sh holds the event and the pcap to the
# call, replay.sh loads the pcap by its URL into a resident sip_far_end and
# calls it as the phone did — the far end must answer as the captured one.
showcase() {
  local dc=(docker compose -f showcase/compose.yaml -p sip-capture-check) rc=0
  trap '"${dc[@]}" down -v --remove-orphans >/dev/null 2>&1' RETURN
  "${dc[@]}" build -q
  "${dc[@]}" up -d --wait redis artifact_store far-end phone capture far-end-replay
  "${dc[@]}" run --rm demo && "${dc[@]}" run --rm replay || rc=1
  [ $rc -eq 0 ] || "${dc[@]}" logs capture phone far-end-replay | tail -60
  return $rc
}

if command -v docker &>/dev/null && docker info &>/dev/null; then
  run "showcase" showcase
else
  echo "  - no docker: the captured call is not stored and replayed"
fi

echo ""
if [ "$FAIL" -gt 0 ]; then
  printf "%b\n" "$ERRORS"
  echo "FAIL ($PASS passed, $FAIL failed)"
  exit 1
fi
echo "OK ($PASS checks)"
