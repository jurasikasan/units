#!/bin/sh
# Warm-up at start: each line of ${CACHE_WARM_FILE} is one speech request
# (JSON Lines), posted to the cache itself once nginx answers, one at a time,
# in the background. Runs from /docker-entrypoint.d before nginx starts.
[ -n "${CACHE_WARM_FILE}" ] || exit 0
[ -r "${CACHE_WARM_FILE}" ] || { echo "warm: ${CACHE_WARM_FILE} unreadable" >&2; exit 1; }
(
  url="http://127.0.0.1:${PORT}"
  for _ in $(seq 60); do curl -sf "$url/health" >/dev/null && break; sleep 1; done
  made=0; failed=0
  while IFS= read -r line || [ -n "$line" ]; do
    [ -z "$line" ] && continue
    code=$(curl -s -o /dev/null -w '%{http_code}' -H 'Content-Type: application/json' \
      --data-binary "$line" "$url/v1/audio/speech")
    if [ "$code" = 200 ]; then made=$((made + 1)); else failed=$((failed + 1)); echo "warm: $code for $line" >&2; fi
  done < "${CACHE_WARM_FILE}"
  echo "warm: done, $made made or kept, $failed failed"
) &
