#!/bin/bash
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

if command -v golangci-lint &>/dev/null; then
  run "lint" golangci-lint run ./...
fi

# The live test (internal/store/minio_store_test.go) needs a real Postgres and
# a real S3. Named in the environment, they are used; otherwise both are
# started here, and when they cannot be the check fails rather than letting
# the test skip — a check that passes without testing the store is a lie.
# SeaweedFS is the S3 (MinIO no longer ships images); the store speaks plain S3.
SEAWEEDFS=chrislusf/seaweedfs:4.01
PG="" S3=""
cleanup() { docker rm -f $PG $S3 >/dev/null 2>&1 || true; }
live_store() {
  command -v docker >/dev/null 2>&1 || { echo "docker is needed to start Postgres and S3 (or set STORE_TEST_DATABASE_URL and STORE_TEST_MINIO_ENDPOINT)"; return 1; }
  PG=$(docker run -d --rm -e POSTGRES_USER=t -e POSTGRES_PASSWORD=t -e POSTGRES_DB=t \
       -p 127.0.0.1::5432 postgres:16-alpine) || { echo "Postgres did not start"; return 1; }
  S3=$(docker run -d --rm -e AWS_ACCESS_KEY_ID=storetest -e AWS_SECRET_ACCESS_KEY=storetest \
       -p 127.0.0.1::9000 "$SEAWEEDFS" server -dir=/data -s3 -s3.port=9000 \
       -volume.max=100 -master.volumeSizeLimitMB=256 -master.volumePreallocate=false \
       -volume.minFreeSpace=1GiB) || { echo "S3 ($SEAWEEDFS) did not start"; return 1; }
  local ok=""
  for _ in $(seq 60); do docker exec "$PG" pg_isready -U t -h 127.0.0.1 >/dev/null 2>&1 && { ok=1; break; }; sleep 0.5; done
  [ -n "$ok" ] || { echo "Postgres not ready"; return 1; }
  S3_ADDR=$(docker port "$S3" 9000 | head -1)
  ok=""
  # Ready is a write it can place: /healthz answers before the volume server
  # has joined the master, and an upload then fails.
  for _ in $(seq 120); do
    curl -fsS "http://$S3_ADDR/healthz" >/dev/null 2>&1 &&
      docker exec "$S3" wget -qO- http://127.0.0.1:9333/dir/assign 2>/dev/null | grep -q '"fid"' && { ok=1; break; }
    sleep 0.5
  done
  [ -n "$ok" ] || { echo "S3 not ready at $S3_ADDR"; return 1; }
  export STORE_TEST_DATABASE_URL="postgres://t:t@$(docker port "$PG" 5432 | head -1)/t?sslmode=disable"
  export STORE_TEST_MINIO_ENDPOINT="$S3_ADDR"
  export MINIO_ACCESS_KEY_ID=storetest MINIO_SECRET_ACCESS_KEY=storetest
}
if [ -z "${STORE_TEST_DATABASE_URL:-}" ]; then
  # Not through run(): that is a subshell, and the exports must reach the test.
  trap cleanup EXIT
  log=$(mktemp)
  if live_store >"$log" 2>&1; then
    echo "  ✓ live store (Postgres + S3)"; PASS=$((PASS + 1))
  else
    echo "  ✗ live store (Postgres + S3)"; FAIL=$((FAIL + 1))
    ERRORS="$ERRORS\n--- live store (Postgres + S3) ---\n$(cat "$log")"
  fi
  rm -f "$log"
fi

run "test" python3 ../scripts/go_tests.py -count=1 ./...

# SeaweedFS keeps one collection per bucket and claims up to 7 volume slots
# for each on its first write; with too few slots the second or third bucket
# finds none and every write fails ("failed to pick 1 from 0 node
# candidates"). So the live test runs again into a second bucket, and the
# master must still have free slots after both. -master.volumePreallocate=false
# makes an unused slot cost no disk; -volume.minFreeSpace guards the host.
if [ -n "$S3" ]; then
  run "test, second bucket" env MINIO_BUCKET=artifact-store-second \
    python3 ../scripts/go_tests.py -count=1 -run TestMinioStoreLive ./internal/store/
  free_slots() {
    local status free
    status=$(docker exec "$S3" wget -qO- http://127.0.0.1:9333/dir/status) || { echo "master /dir/status did not answer"; return 1; }
    free=$(printf '%s' "$status" | python3 -c 'import json,sys; t=json.load(sys.stdin)["Topology"]; print(t["Max"], t["Free"])') ||
      { echo "no Topology Max/Free in /dir/status: $status"; return 1; }
    echo "volume slots after two buckets: Max ${free% *}, Free ${free#* }"
    [ "${free#* }" -gt 0 ] || { echo "no free volume slots left"; return 1; }
  }
  if out=$(free_slots 2>&1); then
    echo "  ✓ free volume slots ($out)"; PASS=$((PASS + 1))
  else
    echo "  ✗ free volume slots"; FAIL=$((FAIL + 1))
    ERRORS="$ERRORS\n--- free volume slots ---\n$out"
  fi
fi

swag_check() {
  git ls-files --error-unmatch docs/swagger.json >/dev/null 2>&1 || return 0
  local swagbin
  if command -v swag >/dev/null 2>&1; then swagbin=$(command -v swag)
  else go install github.com/swaggo/swag/cmd/swag@latest >/dev/null 2>&1 || { echo "swag not found and could not be installed"; return 1; }
       swagbin=$(go env GOPATH)/bin/swag; fi
  local tmp; tmp=$(mktemp -d) || return 1
  "$swagbin" init -g cmd/app/main.go -o "$tmp" >/dev/null 2>&1 || { echo "swag init failed"; rm -rf "$tmp"; return 1; }
  local rc=0
  for f in swagger.json swagger.yaml; do cmp -s "$tmp/$f" "docs/$f" || rc=1; done
  rm -rf "$tmp"
  [ "$rc" = 0 ] || echo "committed swagger spec is stale — run doc.sh"
  return $rc
}
run "spec" swag_check
run "unit" python3 ../scripts/check_unit.py .

echo ""
if [ "$FAIL" -gt 0 ]; then
  printf "%b\n" "$ERRORS"
  echo "FAIL ($PASS passed, $FAIL failed)"
  exit 1
fi
echo "OK ($PASS checks)"
