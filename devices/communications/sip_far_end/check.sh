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

# No -maxdepth: a test nested deeper than a limit would be skipped silently.
if find . -name "*_test.go" | grep -q .; then
  run "test" go test -count=1 ./...
fi

# The unit's image, SIPp in it, replays each synthetic leg; the probe calls
# it as the leg's caller did and holds what comes back to the record: the
# same responses within 200 ms, and the far end's audio byte for byte.
# One image, one container per leg.
replay() {
  local img=sip-far-end:check dir pids=() kind rc=0
  docker build -q -t "$img" . >/dev/null
  dir=$(mktemp -d)
  trap 'rm -rf "$dir"' RETURN
  for kind in early_answer refused_503 cancelled; do
    go run ./cmd/far_end fixture -kind "$kind" -out "$dir/$kind.pcap"
  done
  chmod -R a+rX "$dir"
  for kind in early_answer refused_503 cancelled; do
    docker run --rm -v "$dir:/rec:ro" -e RECORD="/rec/$kind.pcap" "$img" sh -c \
      'far_end serve >/tmp/serve.log 2>&1 & for _ in $(seq 50); do [ -s /tmp/far_end/scenario.xml ] && break; sleep 0.1; done; sleep 0.5;
       far_end probe -record "$RECORD" -to 127.0.0.1:5060 || { cat /tmp/serve.log; exit 1; }' \
      >"$dir/$kind.out" 2>&1 &
    pids+=($!)
  done
  for pid in "${pids[@]}"; do wait "$pid" || rc=1; done
  for kind in early_answer refused_503 cancelled; do
    echo "== $kind"; cat "$dir/$kind.out"
  done
  return $rc
}

if command -v docker &>/dev/null && docker info &>/dev/null; then
  run "replay" replay
else
  echo "  - no docker: the replay through SIPp is not run"
fi

echo ""
if [ "$FAIL" -gt 0 ]; then
  printf "%b\n" "$ERRORS"
  echo "FAIL ($PASS passed, $FAIL failed)"
  exit 1
fi
echo "OK ($PASS checks)"
