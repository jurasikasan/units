#!/bin/sh
# The showcase, then the CPU numbers README quotes: time to first audio (TTFA)
# on upstream's own stream, measured inside the container, and memory.
set -eu
cd "$(dirname "$0")"
docker compose up --build -d --wait zonos3 whisper
trap 'docker compose --profile demo --profile silent down' EXIT
echo "--- an engine that goes silent (UNIT-269)"
docker compose up -d --wait silent
docker compose exec -T silent python3 /silence.py
docker compose rm -sf silent
docker compose --profile demo run --rm demo
echo "--- TTFA on upstream's stream (127.0.0.1:1919 inside the container)"
docker compose exec -T zonos3 python3 - < measure.py
echo "--- memory"
docker stats --no-stream --format '{{.Name}} {{.MemUsage}}' "$(docker compose ps -q zonos3)"
