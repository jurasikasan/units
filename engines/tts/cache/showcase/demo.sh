#!/bin/sh
# The cache as speaking sees it: a phrase made once and then served, every
# change that makes other audio a miss, a warm-up, a refusal, a stream, and
# the voice list passed through. Each step shows X-Cache, the time, and the
# audio's sha256; the upstream's own count says what reached it.
set -u
C=http://cache:8080
U=http://fake_tts:8000
step() { printf '\n== %s\n' "$1"; }
fail() { echo "FAIL: $1"; exit 1; }
# speak BODY OUT → prints "X-Cache time sha256"
speak() {
  curl -s -o "$2" -D /tmp/h -w '%{http_code} %{time_total}s' "$C/v1/audio/speech" \
    -H 'Content-Type: application/json' -d "$1" > /tmp/w
  printf '%s %s %s %s\n' "$(cat /tmp/w | cut -d' ' -f1)" \
    "$(grep -i '^x-cache:' /tmp/h | tr -d '\r' | cut -d' ' -f2)" \
    "$(cut -d' ' -f2 /tmp/w)" "$(sha256sum "$2" | cut -c1-16)"
}
state() { cut -d' ' -f2; }
calls() { curl -s "$U/calls"; echo; }

for _ in $(seq 30); do curl -sf "$C/health" >/dev/null && break; sleep 1; done

GREET='{"model":"zonos3","voice":"ru_vera","input":"Алло, здравствуйте!"}'

step "first time: made upstream (a second), kept"
r=$(speak "$GREET" /tmp/a1); echo "$r"; [ "$(echo "$r" | state)" = miss ] || fail "not a miss"

step "the same again: from the cache, byte for byte, the upstream not asked"
r=$(speak "$GREET" /tmp/a2); echo "$r"; [ "$(echo "$r" | state)" = hit ] || fail "not a hit"
cmp -s /tmp/a1 /tmp/a2 && echo "identical to the first" || fail "bytes differ"
calls

step "anything that changes the audio misses: voice, text, format, speed, instructions"
for b in \
  '{"model":"zonos3","voice":"uk_olena","input":"Алло, здравствуйте!"}' \
  '{"model":"zonos3","voice":"ru_vera","input":"Алло, здравствуйте."}' \
  '{"model":"zonos3","voice":"ru_vera","input":"Алло, здравствуйте!","response_format":"mp3"}' \
  '{"model":"zonos3","voice":"ru_vera","input":"Алло, здравствуйте!","speed":1.2}' \
  '{"model":"zonos3","voice":"ru_vera","input":"Алло, здравствуйте!","instructions":"slowly"}' \
  '{"model":"piper","voice":"ru_vera","input":"Алло, здравствуйте!"}'; do
  r=$(speak "$b" /tmp/x); echo "$r  $b"; [ "$(echo "$r" | state)" = miss ] || fail "not a miss"
done

step "warm-up from CACHE_WARM_FILE at start: its phrases are hits on first use"
curl -s "$C/v1/audio/speech/warm"; echo
r=$(speak '{"model":"zonos3","voice":"ru_vera","input":"Хорошо, до свидания."}' /tmp/x); echo "$r"
[ "$(echo "$r" | state)" = hit ] || fail "a warmed phrase missed"

step "warm-up asked over HTTP, made in the background"
curl -s "$C/v1/audio/speech/warm" -H 'Content-Type: application/json' \
  -d '[{"model":"zonos3","voice":"ru_vera","input":"Подскажите, какой номер вы видите?"},{"model":"zonos3","voice":"ru_vera","input":"Алло, здравствуйте!"}]'; echo
for _ in $(seq 20); do curl -s "$C/v1/audio/speech/warm" | grep -q '"pending":0' && break; sleep 0.5; done
curl -s "$C/v1/audio/speech/warm"; echo
r=$(speak '{"model":"zonos3","voice":"ru_vera","input":"Подскажите, какой номер вы видите?"}' /tmp/x); echo "$r"
[ "$(echo "$r" | state)" = hit ] || fail "not a hit after warm-up"

step "the upstream's refusal passes as it is, and is not kept"
curl -s -w ' %{http_code}\n' "$C/v1/audio/speech" -H 'Content-Type: application/json' \
  -d '{"model":"zonos3","voice":"nobody","input":"x"}'

step "a stream (stream_format sse) passes through, never kept"
curl -s -D - "$C/v1/audio/speech" -H 'Content-Type: application/json' \
  -d '{"model":"zonos3","voice":"ru_vera","input":"x","stream_format":"sse"}' | tr -d '\r' | grep -i -e '^x-cache' -e '^data'

step "the voice list is the upstream's"
curl -s "$C/v1/audio/voices"; echo

step "what reached the upstream, and what the cache holds"
calls
curl -s "$C/health"; echo
