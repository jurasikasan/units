#!/bin/sh
# The whole showcase: phase one, space restarted, phase two. From anywhere:
#   bash space/showcase/run.sh          (KEEP=1 leaves it running)
set -eu
cd "$(dirname "$0")"
dc() { docker compose -f compose.yaml "$@"; }
trap '[ "${KEEP:-}" = 1 ] || dc down -v' EXIT
dc build
dc up -d --wait space bodies
dc run --rm demo
dc restart space
dc run --rm demo restarted
