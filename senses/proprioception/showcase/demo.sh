#!/bin/sh
# The demo is a body. It checks:
#   - open answers a session and where to tell it how the body is;
#   - told of empty hands, then of a cup somebody put there, it says each time
#     what is so now, and once that the cup was put in the hand;
#   - words that are words already are told as they came, from who sent them;
#   - told what the body is doing, it says so beside what the hands hold;
#   - told that nobody knows of the hands, it says nothing of them;
#   - a pack it cannot read is refused (400), and nothing is said of it.
set -eu
U=${PROPRIOCEPTION:-http://proprioception:8080}
RH=${REDIS_HOST:-redis}
RP=${REDIS_PORT:-6379}

ok() { echo "ok: $1"; }
fail() { echo "FAIL: $1"; exit 1; }
post() { wget -qO- --header "Content-Type: ${3:-application/json}" --header "Accept: application/json, text/event-stream" --post-data "$2" "$1"; }
said() { redis-cli -h "$RH" -p "$RP" --raw XRANGE proprioception_events - +; }

for _ in $(seq 60); do wget -qO- "$U/health" >/dev/null 2>&1 && break; sleep 0.5; done
out=$(post "$U/mcp" '{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"open","arguments":{"idle_timeout_ms":0}}}')
in=$(echo "$out" | sed -n 's/.*"structuredContent":{[^}]*"proprioception_in":"\([^"]*\)".*/\1/p')
[ -n "$in" ] || fail "open: $out"
ok "a session, told at $in"

S=application/senml+json
post "$in" '[{"bn":"urn:body:a:","bt":1798711200,"n":"hands","v":0}]' $S >/dev/null
said | grep -q "Your hands are empty now." || fail "empty hands: $(said)"
ok "Your hands are empty now."

CUP='"bn":"urn:thing:coffee-1:","vs":"a cup of black coffee"'
post "$in" "[{\"bn\":\"urn:body:a:\",\"bt\":1798711205,\"n\":\"hands\",\"v\":1},{$CUP,\"n\":\"held\"},{$CUP,\"n\":\"put\",\"by\":\"tikhon\"}]" $S >/dev/null
post "$in" '[{"bn":"urn:dev:narrator:","bt":1798711207,"n":"description","vs":"Your left arm has gone to sleep."}]' $S >/dev/null
for words in "In your hands now: coffee-1 (a cup of black coffee)." "tikhon put coffee-1 (a cup of black coffee) in your hand." \
  "Your left arm has gone to sleep." '"source":"urn:dev:narrator:"' '"started_at":"2026-12-31T10:00:07.000Z"'; do
  said | grep -qF "$words" || fail "$words: $(said)"
  ok "$words"
done

post "$in" '[{"bn":"urn:body:a:","bt":1798711208,"n":"state","vs":"asleep, her head on the desk"}]' $S >/dev/null
words="Others see you now: asleep, her head on the desk. In your hands now: coffee-1 (a cup of black coffee)."
said | grep -qF "$words" || fail "$words: $(said)"
ok "$words"
post "$in" '[{"bn":"urn:body:a:","bt":1798711208.5,"n":"state","vs":""}]' $S >/dev/null

post "$in" '[{"bn":"urn:body:a:","bt":1798711209,"n":"hands","vb":false}]' $S >/dev/null
said | grep -q '"text":""' || fail "nothing known of them: $(said)"
ok "nothing is known of the hands, nothing is said of them"

n=$(said | wc -l)
post "$in" '[{"bn":"urn:body:a:","n":"feet","v":2}]' $S >/dev/null 2>&1 && fail "a pack it cannot read was taken"
[ "$(said | wc -l)" = "$n" ] || fail "something was said of it"
ok "a pack it cannot read is refused, and nothing said"
echo PASS
