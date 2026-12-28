#!/bin/sh
# The nginx cache as speaking sees it: a phrase made once and then served,
# the same request spelled another way served too, the same text typed
# another way (quotes, dashes, spaces) served too, every change that makes
# other audio a miss, identical requests at once made once, the warm-up
# file's phrases, a refusal, a stream, an oversized body, the voice list.
# Each step shows status, X-Cache, time and the audio's sha256; the
# upstream's own count says what reached it.
set -u
C=http://cache:8080
U=http://fake_tts:8000
step() { printf '\n== %s\n' "$1"; }
fail() { echo "FAIL: $1"; exit 1; }
speak() {
  curl -s -o "$2" -D "$2.h" -w '%{http_code} %{time_total}s' "$C/v1/audio/speech" -H "X-Cache-Renew: ${3:-}" \
    -H 'Content-Type: application/json' --data-binary "$1" > "$2.w"
  printf '%s %s %s %s\n' "$(cut -d' ' -f1 "$2.w")" \
    "$(grep -i '^x-cache:' "$2.h" | tr -d '\r' | cut -d' ' -f2)" \
    "$(cut -d' ' -f2 "$2.w")" "$(sha256sum "$2" | cut -c1-16)"
}
state() { cut -d' ' -f2; }
calls() { curl -s "$U/calls" | tr -dc 0-9; }

for _ in $(seq 30); do curl -sf "$C/health" >/dev/null && break; sleep 1; done
curl -s "$C/health"; echo

GREET='{"model":"zonos3","voice":"ru_vera","input":"Алло, здравствуйте!"}'

step "first time: made upstream (a second), kept"
r=$(speak "$GREET" /tmp/a1); echo "$r"; [ "$(echo "$r" | state)" = MISS ] || fail "not a miss"

step "the same again: from the cache, byte for byte, the upstream not asked"
before=$(calls)
r=$(speak "$GREET" /tmp/a2); echo "$r"; [ "$(echo "$r" | state)" = HIT ] || fail "not a hit"
cmp -s /tmp/a1 /tmp/a2 && echo "identical to the first" || fail "bytes differ"
[ "$(calls)" = "$before" ] && echo "upstream calls still $before" || fail "upstream was asked"

step "the same request spelled another way (order, spaces, \\u escapes): the same key"
r=$(speak '{ "input" : "Алло, здравствуйте!", "voice":"ru_vera",  "model":"zonos3" }' /tmp/a3); echo "$r"
[ "$(echo "$r" | state)" = HIT ] && cmp -s /tmp/a1 /tmp/a3 || fail "not the same entry"

step "the same text typed another way (quotes, dashes, ellipsis, spaces): the same entry; the upstream got it as asked"
r=$(speak '{"model":"zonos3","voice":"ru_vera","input":"\u201cHello \u2014  world\u2026\u201d"}' /tmp/t1); echo "$r"
[ "$(echo "$r" | state)" = MISS ] || fail "not a miss"
curl -s "$U/heard" | grep -qxF '“Hello —  world…”' && echo 'upstream got: “Hello —  world…”' || fail "the upstream did not get the text as asked"
r=$(speak '{"model":"zonos3","voice":"ru_vera","input":" \"Hello - world...\" "}' /tmp/t2); echo "$r"
[ "$(echo "$r" | state)" = HIT ] && cmp -s /tmp/t1 /tmp/t2 || fail "not the same entry"

step "what is read aloud differently stays apart: . and ?, case"
for b in '{"model":"zonos3","voice":"ru_vera","input":"Hello."}' \
         '{"model":"zonos3","voice":"ru_vera","input":"Hello?"}' \
         '{"model":"zonos3","voice":"ru_vera","input":"HELLO."}'; do
  r=$(speak "$b" /tmp/x); echo "$r  $b"; [ "$(echo "$r" | state)" = MISS ] || fail "not a miss"
done

step "anything that changes the audio misses: voice, text, format, speed, instructions, model"
for b in \
  '{"model":"zonos3","voice":"uk_olena","input":"Алло, здравствуйте!"}' \
  '{"model":"zonos3","voice":"ru_vera","input":"Алло, здравствуйте."}' \
  '{"model":"zonos3","voice":"ru_vera","input":"Алло, здравствуйте!","response_format":"mp3"}' \
  '{"model":"zonos3","voice":"ru_vera","input":"Алло, здравствуйте!","speed":1.2}' \
  '{"model":"zonos3","voice":"ru_vera","input":"Алло, здравствуйте!","instructions":"slowly"}' \
  '{"model":"piper","voice":"ru_vera","input":"Алло, здравствуйте!"}'; do
  r=$(speak "$b" /tmp/x); echo "$r  $b"; [ "$(echo "$r" | state)" = MISS ] || fail "not a miss"
done

step "four identical requests at once: made once, the rest wait for it (proxy_cache_lock)"
before=$(calls)
B='{"model":"zonos3","voice":"ru_vera","input":"Четыре сразу."}'
for i in 1 2 3 4; do speak "$B" "/tmp/c$i" > "/tmp/c$i.r" & done; wait
cat /tmp/c1.r /tmp/c2.r /tmp/c3.r /tmp/c4.r
echo "upstream calls: $((  $(calls) - before ))"
[ $(( $(calls) - before )) = 1 ] || fail "made more than once"
for i in 2 3 4; do cmp -s /tmp/c1 "/tmp/c$i" || fail "answers differ"; done

step "warm-up from CACHE_WARM_FILE at start (JSON Lines, written by hand): hits on first use"
for b in '{"model":"zonos3","voice":"ru_vera","input":"Алло? Вы меня слышите?"}' \
         '{"model":"zonos3","voice":"ru_vera","input":"Хорошо, до свидания.","response_format":"wav"}'; do
  r=$(speak "$b" /tmp/x); echo "$r  $b"; [ "$(echo "$r" | state)" = HIT ] || fail "a warmed phrase missed"
done

step "the upstream's refusal passes as it is, and is not kept"
for i in 1 2; do
  curl -s -D /tmp/rh -w ' %{http_code}' "$C/v1/audio/speech" -H 'Content-Type: application/json' \
    -d '{"model":"zonos3","voice":"nobody","input":"x"}'; echo " $(grep -i '^x-cache' /tmp/rh | tr -d '\r')"
done

step "one entry made anew (X-Cache-Renew: 1): the new audio takes the old one's place"
r=$(speak "$GREET" /tmp/n1 1); echo "$r"; [ "$(echo "$r" | state)" = BYPASS ] || fail "not made anew"
cmp -s /tmp/a1 /tmp/n1 && fail "still the old audio"
r=$(speak "$GREET" /tmp/n2); echo "$r"; [ "$(echo "$r" | state)" = HIT ] && cmp -s /tmp/n1 /tmp/n2 || fail "the new audio was not kept"

step "made anew while the upstream fails: its answer passes, the entry stays"
curl -s "$U/break" >/dev/null
r=$(speak "$GREET" /tmp/n3 1); echo "$r"; [ "$(echo "$r" | cut -d' ' -f1)" = 503 ] || fail "the failure did not pass"
r=$(speak "$GREET" /tmp/n4); echo "$r"; [ "$(echo "$r" | state)" = HIT ] && cmp -s /tmp/n1 /tmp/n4 || fail "the entry was lost"

step "a stream (stream_format sse) passes, never kept"
for i in 1 2; do
  curl -s -D - "$C/v1/audio/speech" -H 'Content-Type: application/json' \
    -d '{"model":"zonos3","voice":"ru_vera","input":"x","stream_format":"sse"}' | tr -d '\r' | grep -i -e '^x-cache' -e '^data'
done

step "a body over 1m is refused, never cached under an empty key"
head -c 1100000 /dev/zero | tr '\0' a > /tmp/big
printf '{"model":"zonos3","voice":"ru_vera","input":"%s"}' "$(cat /tmp/big)" > /tmp/big.json
code=$(curl -s -o /dev/null -w '%{http_code}' "$C/v1/audio/speech" -H 'Content-Type: application/json' --data-binary @/tmp/big.json)
echo "$code"; [ "$code" = 413 ] || fail "not refused"

step "not JSON: passed to the upstream, not cached"
curl -s -D /tmp/nh -o /dev/null -w '%{http_code}' "$C/v1/audio/speech" -d 'not json'; echo " $(grep -i '^x-cache' /tmp/nh | tr -d '\r')"

step "the voice list is the upstream's"
curl -s "$C/v1/audio/voices"; echo

step "what reached the upstream"
echo "calls: $(calls)"
