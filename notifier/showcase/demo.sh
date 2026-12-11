#!/bin/sh
# A failure three times and its recovery, as a watcher would publish them, and
# what reached Telegram and the mailbox. Folded repeats are one message; the
# recovery is told and says how many were folded. `showcase` runs as two
# copies on one stream: every count below is one all the same.
set -u
step() { printf '\n== %s\n' "$1"; }
fail() { echo "FAIL: $1"; exit 1; }
failure() { # redis service id
  redis-cli -h "$1" XADD ops_events '*' service ingest stage parse severity error \
    entity document entity_id "doc-$2" reason "parser returned no text" >/dev/null
}
telegram() { wget -qO- http://fake_telegram:8080/; }
subjects() { wget -qO- http://mailpit:8025/api/v1/messages | grep -o '"Subject":"[^"]*"'; }
count() { grep -c "$1" || true; }

step "showcase (two copies, telegram and mail): ingest/parse fails three times, then is back"
for i in 1 2 3; do failure redis "$i"; done
sleep 1
redis-cli -h redis XADD ops_events '*' service ingest stage parse severity resolved \
  reason "parser reads documents again" >/dev/null

step "showcase-mail (mail only): ingest/parse fails once"
failure redis_mail 1

for _ in $(seq 30); do
  [ "$(subjects | count 'ingest / parse')" -ge 3 ] && [ "$(telegram | count '✅')" -ge 1 ] && break
  sleep 1
done

step "what Telegram got"
telegram; echo
step "what the mailbox got (subjects)"
subjects

[ "$(telegram | count 'showcase 🟢 started')" = 1 ]       || fail "telegram: not one start message for two copies"
[ "$(telegram | count 'showcase 🔴 ingest / parse')" = 1 ] || fail "telegram: the failure is not one folded message"
[ "$(telegram | count 'showcase ✅ ingest / parse')" = 1 ] || fail "telegram: no recovery"
telegram | grep -q '2 more of the failure were folded'    || fail "telegram: the recovery does not count the folded repeats"
[ "$(telegram | count 'showcase-mail')" = 0 ]              || fail "telegram: the mail-only notifier sent to telegram"

[ "$(subjects | count '"showcase 🔴 ingest / parse"')" = 1 ]      || fail "mail: the failure is not one mail"
[ "$(subjects | count '"showcase ✅ ingest / parse"')" = 1 ]      || fail "mail: no recovery"
[ "$(subjects | count '"showcase-mail 🔴 ingest / parse"')" = 1 ] || fail "mail: the mail-only notifier's failure did not arrive"
[ "$(subjects | count '"showcase 🟢 started')" = 1 ]               || fail "mail: not one start message for two copies"
[ "$(subjects | count '"showcase-mail 🟢 started')" = 1 ]          || fail "mail: the mail-only notifier did not say it started"

echo; echo "PASS"
