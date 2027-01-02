#!/bin/bash
# Runs truth.py beside things.yaml's units and does what it asks: a line "do:
# kill space" or "do: start space" is done to that container, nothing else is
# touched, and it is told so. Everything it made is taken down at the end.
set -euo pipefail
cd "$(dirname "$0")"
dc() { docker compose -p space-truth -f things.yaml "$@"; }
trap 'dc down -v >/dev/null 2>&1' EXIT
dc build
dc up -d --wait space bodies
coproc DEMO { dc run -T --rm --no-deps --entrypoint python3 demo -u /truth.py 2>&1; }
pid=$DEMO_PID
exec 3<&"${DEMO[0]}" 4>&"${DEMO[1]}"
while read -r line <&3; do
  echo "$line"
  case "$line" in
    "do: "*)
      # by docker itself: compose would wait for what a unit depends on
      read -r _ what unit <<<"$line"
      docker "$what" "$(dc ps -aq "$unit")" </dev/null >/dev/null || echo "could not $what $unit"
      echo done >&4 ;;
  esac
done
wait "$pid"
