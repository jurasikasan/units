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

# The bodies are a fake host in the tests (an httptest server answering as
# body CONTRACT §2.4 and §2.7 say). The store's SQL and the bodies' streams
# are tested against a real Postgres and Redis, started here in docker when
# nobody named one; without either, those tests skip and say so.
PG=""
RD=""
cleanup() { docker rm -f $PG $RD >/dev/null 2>&1 || true; }
if [ -z "${SPACE_TEST_DATABASE_URL:-}" ] && command -v docker >/dev/null 2>&1; then
  PG=$(docker run -d --rm -e POSTGRES_USER=t -e POSTGRES_PASSWORD=t -e POSTGRES_DB=t \
       -p 127.0.0.1::5432 postgres:16-alpine 2>/dev/null || true)
  if [ -n "$PG" ]; then
    trap cleanup EXIT
    for _ in $(seq 60); do docker exec "$PG" pg_isready -U t -h 127.0.0.1 >/dev/null 2>&1 && break; sleep 0.5; done
    export SPACE_TEST_DATABASE_URL="postgres://t:t@$(docker port "$PG" 5432 | head -1)/t?sslmode=disable"
  fi
fi
[ -n "${SPACE_TEST_DATABASE_URL:-}" ] || echo "  - no Postgres: the live store test will skip"

if [ -z "${SPACE_TEST_REDIS_ADDR:-}" ] && command -v docker >/dev/null 2>&1; then
  RD=$(docker run -d --rm -p 127.0.0.1::6379 redis:7-alpine 2>/dev/null || true)
  if [ -n "$RD" ]; then
    trap cleanup EXIT
    for _ in $(seq 60); do docker exec "$RD" redis-cli ping >/dev/null 2>&1 && break; sleep 0.5; done
    export SPACE_TEST_REDIS_ADDR="$(docker port "$RD" 6379 | head -1)"
  fi
fi
[ -n "${SPACE_TEST_REDIS_ADDR:-}" ] || echo "  - no Redis: the live stream test will skip"

run "test" go test -race -count=1 ./...

echo ""
if [ "$FAIL" -gt 0 ]; then
  printf "%b\n" "$ERRORS"
  echo "FAIL ($PASS passed, $FAIL failed)"
  exit 1
fi
echo "OK ($PASS checks)"
