#!/bin/bash
# gate's own code is gate-keys, the checker for API keys: built, vetted,
# formatted and tested here. The rest is configuration: the checks are that
# Authelia accepts it, that the manifest holds, that the showcase's demo
# passes, and that a session, a program's refresh token and its API key
# outlive gate restarted and gate recreated on a new address.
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

free_port() { python3 -c 'import socket; s=socket.socket(); s.bind(("127.0.0.1", 0)); print(s.getsockname()[1])'; }
GATE_PORT=$(free_port)
MAILPIT_PORT=$(free_port)
export GATE_PORT MAILPIT_PORT
# Its own image too: another check building units-gate at the same time
# tags its own.
export COMPOSE_PROJECT_NAME="gate-check-$$" UNITS_TAG="gate-check-$$"
compose() { docker compose -f showcase/compose.yaml "$@"; }
gofmt_check() {
  local bad
  bad=$(gofmt -l .)
  [ -z "$bad" ] && return 0
  echo "not gofmt'd:"
  echo "$bad"
  return 1
}
run "go build" go build ./...
run "go vet"   go vet ./...
run "gofmt"    gofmt_check
if command -v golangci-lint &>/dev/null; then
  run "lint" golangci-lint run ./...
fi
run "go test"  go test ./...

trap 'compose --profile demo down -v --remove-orphans >/dev/null 2>&1 || true; docker image rm "units-gate:$UNITS_TAG" "units-gate-demo:$UNITS_TAG" >/dev/null 2>&1 || true' EXIT

run "build"  compose --profile demo build -q
run "config" compose run --rm --no-deps gate authelia validate-config
basic_opt_in() {
  compose run --rm --no-deps -e GATE_API_BASIC=true gate authelia validate-config &&
  compose run --rm --no-deps -e GATE_API_BASIC=true gate authelia config template | grep -q 'schemes: \[Basic, Bearer\]'
}
run "config, Basic opted in" basic_opt_in
run "gate-token compiles" python3 -c 'import sys; compile(open(sys.argv[1]).read(), sys.argv[1], "exec")' client/gate-token
run "unit"   python3 ../scripts/check_unit.py .
run "up"     compose up -d --wait
run "demo"   compose run --rm demo
run "restart" compose restart gate
run "up again" compose up -d --wait
run "session and a program's refresh token survive" compose run --rm demo session
run "gate on a new address" env COMPOSE_FILE=showcase/compose.yaml ../scripts/move_address.sh gate
run "nginx finds it there" compose run --rm demo session
# The door and gate-user write users.yml at once: three accounts each, all
# there after.
together() {
  compose exec -T gate sh -c 'for n in c1 c2 c3; do echo pw | gate-user add $n@example.com || exit 1; done' &
  local cli=$!
  compose run --rm demo together || { wait $cli; return 1; }
  wait $cli || return 1
  local n
  n=$(compose exec -T gate gate-user list | grep -Ec '^[cd][123]@') || true
  [ "$n" = 6 ] || { echo "$n of 6 accounts"; return 1; }
  compose exec -T gate sh -c 'for n in c1 c2 c3 d1 d2 d3; do gate-user remove $n@example.com || exit 1; done'
}
run "the door and gate-user at once lose nothing" together
# What Authelia would refuse at its next start is refused when it is made.
clash() {
  compose exec -T gate sh -c '
    ! echo pw | gate-user add adapter Carol.Smith@Example.com 2>/tmp/said && grep -q "another account, carol.smith@example.com" /tmp/said &&
    ! echo pw | gate-user add Alice@example.com other@example.com 2>/tmp/said && grep -q "another account, alice" /tmp/said'
}
run "an email that is another's name, a name that is another's email: refused" clash
no_secret_logged() {
  local n
  n=$(compose logs gate 2>&1 | grep -Ec 'argon2id|gate_[A-Za-z0-9_-]{20}|[a-z]+-own-password') || true
  [ "$n" = 0 ] || { echo "$n lines of the log hold a key, a hash or a password"; return 1; }
}
run "no key, hash or password in the log" no_secret_logged
# An admin's keys: none for an account that is not there, the list never
# shows a key, and one revoked leaves robot's other key, token and session.
keys_admin() {
  compose exec -T gate sh -c '! gate-user key add nobody x 2>/dev/null &&
    gate-user key list robot > /tmp/keys && ! grep -q gate_ /tmp/keys &&
    cut -f2 /tmp/keys | tr "\n" " " | grep -qx "laptop ci brief " &&
    gate-user key remove robot ci'
}
run "an admin's keys; ci revoked" keys_admin
run "one key revoked, the rest pass" compose run --rm demo keys
# The walk had carol reset her password, so Authelia has rewritten users.yml
# in its own layout; gate-user is to work on it as it is.
admin() {
  compose exec -T gate sh -c 'echo dave-showcase | gate-user add dave@example.com &&
    gate-user remove carol.smith@example.com && gate-user remove robot &&
    gate-user list | cut -f1 | tr "\n" " "' | grep -qx 'alice bob dave@example.com ' && sleep 2
}
run "an admin adds dave, removes carol and robot" admin
run "and gate sees it" compose run --rm demo accounts
# What the old robot left is still in Authelia's stores, and is to go when
# robot is made again.
again() {
  compose exec -T gate sh -c 'echo robot-again | gate-user add robot robot@example.com' && sleep 2 &&
    compose run --rm demo again
}
run "robot made again has nothing of the old one" again
# Not sure that all is cleared, it makes no account.
no_redis() {
  compose exec -T gate sh -c '! echo pw | GATE_REDIS_HOST=nowhere gate-user add frank@example.com 2>/tmp/said &&
    grep -q "old sessions" /tmp/said && ! gate-user list | grep -q frank'
}
run "no Redis, no account made" no_redis

echo ""
if [ "$FAIL" -gt 0 ]; then
  printf "%b\n" "$ERRORS"
  echo "FAIL ($PASS passed, $FAIL failed)"
  exit 1
fi
echo "OK ($PASS checks)"
