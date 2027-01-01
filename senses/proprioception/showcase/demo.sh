#!/bin/sh
# The demo is a body. It checks:
#   - open answers a session and where to tell it how the body is;
#   - told of empty hands, then of a cup somebody put there, it says each time
#     what is so now, and once that the cup was put in the hand;
#   - told nothing of the hands, it says nothing of them;
#   - a pack it cannot read is refused (400), and nothing is said of it.
set -eu
U=${PROPRIOCEPTION:-http://proprioception:8080}
RH=${REDIS_HOST:-redis}
RP=${REDIS_PORT:-6379}

ok() { echo "ok: $1"; }
fail() { echo "FAIL: $1"; exit 1; }
post() { wget -qO- --header "Content-Type: application/json" --header "Accept: application/json, text/event-stream" --post-data "$2" "$1"; }
said() { redis-cli -h "$RH" -p "$RP" --raw XRANGE proprioception_events - +; }

for _ in $(seq 60); do wget -qO- "$U/health" >/dev/null 2>&1 && break; sleep 0.5; done
out=$(post "$U/mcp" '{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"open","arguments":{"idle_timeout_ms":0}}}')
in=$(echo "$out" | sed -n 's/.*"structuredContent":{[^}]*"proprioception_in":"\([^"]*\)".*/\1/p')
[ -n "$in" ] || fail "open: $out"
ok "a session, told at $in"

post "$in" '{"at":"2026-12-31T10:00:00Z","hands":[]}' >/dev/null
said | grep -q "Your hands are empty now." || fail "empty hands: $(said)"
ok "Your hands are empty now."

CUP='{"id":"coffee-1","description":"a cup of black coffee"}'
post "$in" "{\"at\":\"2026-12-31T10:00:05Z\",\"hands\":[$CUP],\"changed\":[{\"at\":\"2026-12-31T10:00:05Z\",\"what\":\"put\",\"thing\":$CUP,\"by\":\"tikhon\"}]}" >/dev/null
for words in "In your hands now: coffee-1 (a cup of black coffee)." "tikhon put coffee-1 (a cup of black coffee) in your hand."; do
  said | grep -qF "$words" || fail "$words: $(said)"
  ok "$words"
done

post "$in" '{"at":"2026-12-31T10:00:09Z","hands":null}' >/dev/null
said | grep -q '"text":""' || fail "nothing known of them: $(said)"
ok "nothing is known of the hands, nothing is said of them"

n=$(said | wc -l)
post "$in" '{"at":"2026-12-31T10:00:09Z","feet":[]}' >/dev/null 2>&1 && fail "a pack it cannot read was taken"
[ "$(said | wc -l)" = "$n" ] || fail "something was said of it"
ok "a pack it cannot read is refused, and nothing said"
echo PASS
