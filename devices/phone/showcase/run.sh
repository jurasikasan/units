#!/bin/sh
# The whole showcase: phase one, the phone host restarted, phase two. From
# anywhere:   sh devices/phone/showcase/run.sh     (KEEP=1 leaves it running)
set -eu
cd "$(dirname "$0")"
dc() { docker compose -f compose.yaml "$@"; }
trap '[ "${KEEP:-}" = 1 ] || dc down -v' EXIT
dc build
dc up -d tuwunel phone
dc run --rm demo
dc restart phone
dc run --rm demo sh /demo.sh restarted
