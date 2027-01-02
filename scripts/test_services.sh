# shellcheck shell=bash
# The Redis and the Postgres a unit's tests need, for its check.sh to source after its run():
#
#   . ../scripts/test_services.sh
#   service redis    BRAIN_TEST_REDIS_ADDR
#   service postgres MEMORY_TEST_DATABASE_URL
#
# Each leaves the variable set: as it was, when somebody named one, else to a throwaway started in
# docker and removed when the check ends. When it cannot, that is a failure of the check, said
# like any other: tests that skip for want of it have tested nothing.

SERVICES=()
trap '[ "${#SERVICES[@]}" -eq 0 ] || docker rm -f "${SERVICES[@]}" >/dev/null 2>&1 || true' EXIT

service() { # $1: redis or postgres; $2: the variable its address goes to
  local log
  [ -z "${!2:-}" ] || return 0
  log=$(mktemp)
  # Not through run(): that is a subshell, and the address must reach the tests.
  if "start_$1" "$2" >"$log" 2>&1; then
    echo "  ✓ $1"
    PASS=$((PASS + 1))
  else
    echo "  ✗ $1"
    ERRORS="$ERRORS\n--- $1 for the tests (or name one in $2) ---\n$(cat "$log")"
    FAIL=$((FAIL + 1))
  fi
  rm -f "$log"
}

start_redis() {
  local id
  id=$(docker run -d --rm -p 127.0.0.1::6379 redis:7-alpine) || return 1
  SERVICES+=("$id")
  answers docker exec "$id" redis-cli ping || return 1
  export "$1=$(docker port "$id" 6379 | head -1)"
}

start_postgres() {
  local id
  id=$(docker run -d --rm -e POSTGRES_USER=t -e POSTGRES_PASSWORD=t -e POSTGRES_DB=t \
    -p 127.0.0.1::5432 postgres:16-alpine) || return 1
  SERVICES+=("$id")
  # By TCP: while it sets itself up it answers on its own socket only.
  answers docker exec "$id" pg_isready -U t -h 127.0.0.1 || return 1
  export "$1=postgres://t:t@$(docker port "$id" 5432 | head -1)/t?sslmode=disable"
}

answers() {
  for _ in $(seq 120); do
    "$@" >/dev/null 2>&1 && return 0
    sleep 0.25
  done
  echo "started, but did not answer in 30 s: $*"
  return 1
}
