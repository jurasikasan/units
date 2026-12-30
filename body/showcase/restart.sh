#!/bin/bash
# Runs restart.py beside the units and does what it asks: a line "do: kill
# hearing" or "do: start hearing" is done to that container, nothing else is
# touched, and it is told so. Everything it made is taken down at the end.
set -euo pipefail
cd "$(dirname "$0")"
dc() { docker compose -f restart.yaml "$@"; }
trap 'dc down -v >/dev/null 2>&1' EXIT
dc up --build -d --wait redis engines bodies demo
coproc DEMO { dc exec -T demo python3 -u /restart.py 2>&1; }
pid=$DEMO_PID
exec 3<&"${DEMO[0]}" 4>&"${DEMO[1]}"
while read -r line <&3; do
  echo "$line"
  case "$line" in
    "do: "*) read -r _ what unit <<<"$line"; dc "$what" "$unit" </dev/null >/dev/null 2>&1; echo done >&4 ;;
  esac
done
wait "$pid"
