#!/bin/sh
# Walks through the gate with curl, the way a browser and a program would.
#   demo.sh          the whole walk; it ends logged in, the session kept in /jar
#   demo.sh session  that session still opens the page (after gate restarts)
#   demo.sh together an admin adds accounts over HTTP, as gate-user does beside
#   demo.sh keys     after an admin revoked robot's ci key
#   demo.sh accounts after an admin added and removed accounts
#   demo.sh again    after an admin made robot again
set -u
B="https://gate.localhost:$GATE_PORT"
JAR=/jar/cookies
MAIL=http://mailpit:8025/api/v1
FAILED=0

c() { curl -sk --connect-to "gate.localhost:$GATE_PORT:nginx:443" -b "$JAR" -c "$JAR" "$@"; }
code() { c -o /dev/null -w '%{http_code}' "$@"; }
expect() {
  if [ "$2" = "$3" ]; then printf '  %-42s %s\n' "$1" "$2"
  else printf '  %-42s got %s, want %s\n' "$1" "$2" "$3"; FAILED=1; fi
}
# A program: no cookie jar; its tokens in a file of its own.
TOKENS=/jar/robot-tokens.json
export GATE_CACERT=/certs/public.crt GATE_CONNECT_TO=nginx:443
p() { curl -sk --connect-to "gate.localhost:$GATE_PORT:nginx:443" "$@"; }
pcode() { p -o /dev/null -w '%{http_code}' "$@"; }
# robot's API keys, made by an admin (the seed) and handed over in /jar.
key() { cat "/jar/key-$1"; }
kwho() { p -H "Authorization: Bearer $(key "$1")" "$B/api/whoami.txt" | sed -n 's/^principal=//p'; }
kcode() { pcode -H "Authorization: Bearer $(key "$1")" "$B/api/whoami.txt"; }
# The person who let robot in, logged in as robot: their browser's jar.
pjar=/jar/person
# A second person's browser, beside the first: its own cookie jar.
carol() { curl -sk --connect-to "gate.localhost:$GATE_PORT:nginx:443" -b /jar/carol -c /jar/carol -o /dev/null -w '%{http_code}' "$@"; }
login() {
  code -X POST "$B/auth/api/firstfactor" -H 'Content-Type: application/json' \
    -d "{\"username\":\"$1\",\"password\":\"$2\",\"keepMeLoggedIn\":false}"
}
# The admin's door, as the browser at $JAR: method, path, body; the status, the answer in /tmp/said.
admin() {
  curl -sk --connect-to "gate.localhost:$GATE_PORT:nginx:443" -b "$JAR" -o /tmp/said -w '%{http_code}' \
    -X "$1" -H 'Content-Type: application/json' ${3:+-d "$3"} "$B/gate/api/$2"
}
said() { sed -n "s/.*\"$1\":\"\([^\"]*\)\".*/\1/p" /tmp/said; }
# Follows the link mailed to an address and sets a new password: the status.
mails() { c "$MAIL/search?query=to:$1" | grep -o '"ID":"[^"]*"' | cut -d'"' -f4; }
reset_link() {
  before=$(mails "$1" | wc -l)
  c -o /dev/null -X POST "$B/auth/api/reset-password/identity/start" -H 'Content-Type: application/json' \
    -d "{\"username\":\"$1\"}"
  for _ in $(seq 50); do [ "$(mails "$1" | wc -l)" -gt "$before" ] && break; sleep 0.1; done
  c "$MAIL/message/$(mails "$1" | head -1)" | grep -o "$B/auth/reset-password/step2?token=[^\"<\\\\ ]*" | head -1
}
set_password() {
  c -o /dev/null -X POST "$B/auth/api/reset-password/identity/finish" -H 'Content-Type: application/json' \
    -d "{\"token\":\"${1#*token=}\"}"
  code -X POST "$B/auth/api/reset-password" -H 'Content-Type: application/json' -d "{\"password\":\"$2\"}"
}

if [ "${1:-}" = session ]; then
  echo "the session kept before"
  expect "still opens the page" "$(code "$B/")" 200
  echo "the program's refresh token kept before"
  expect "still gets an access token for robot" "$(p -H "Authorization: Bearer $(gate-token token --refresh --file "$TOKENS")" \
    "$B/api/whoami.txt" | sed -n 's/^principal=//p')" robot
  echo "the program's API key made before"
  expect "still passes as robot" "$(kwho laptop)" robot
  exit $FAILED
fi

# While this runs, gate-user adds accounts too; none is to be lost.
if [ "${1:-}" = together ]; then
  login alice alice-showcase >/dev/null
  echo "the door and gate-user at the same time"
  for n in d1 d2 d3; do
    expect "$n over HTTP" "$(admin POST accounts "{\"name\":\"$n@example.com\"}")" 201
  done
  exit $FAILED
fi

# After the walk, an admin ran: gate-user key remove robot ci.
if [ "${1:-}" = keys ]; then
  echo "an admin revoked robot's ci key"
  expect "ci on the API" "$(kcode ci)" 401
  expect "  … its other key, laptop" "$(kwho laptop)" robot
  expect "  … its OAuth token" "$(p -H "Authorization: Bearer $(gate-token token --refresh --file "$TOKENS")" \
    "$B/api/whoami.txt" | sed -n 's/^principal=//p')" robot
  expect "  … its session" "$(curl -sk --connect-to "gate.localhost:$GATE_PORT:nginx:443" -b "$pjar" \
    "$B/api/whoami.txt" | sed -n 's/^principal=//p')" robot
  exit $FAILED
fi

# After the walk, an admin ran: gate-user add dave@example.com < dave-showcase;
# gate-user remove carol.smith@example.com; gate-user remove robot.
if [ "${1:-}" = accounts ]; then
  echo "accounts an admin changed after the walk"
  expect "dave, added after Authelia rewrote the file" "$(login dave@example.com dave-showcase)" 200
  expect "  … X-Principal-Id" "$(c "$B/api/whoami.txt" | sed -n 's/^principal=//p')" dave@example.com
  expect "carol removed: her open session" "$(carol "$B/api/whoami.txt")" 401
  expect "  … and she logs in no more" "$(login carol.smith@example.com carol-own-password)" 401
  expect "robot removed: the token it holds" "$(pcode -H "Authorization: Bearer $(gate-token token --file "$TOKENS")" "$B/api/whoami.txt")" 401
  # Authelia still trades the refresh token; what it gives passes no door.
  expect "  … and one refreshed after" "$(pcode -H "Authorization: Bearer $(gate-token token --refresh --file "$TOKENS")" "$B/api/whoami.txt")" 401
  expect "  … and its API key" "$(kcode laptop)" 401
  exit $FAILED
fi

# After that, an admin ran: gate-user add robot robot@example.com < robot-again.
if [ "${1:-}" = again ]; then
  echo "robot made again, with nothing of the old one"
  expect "the session the old one left open" "$(curl -sk --connect-to "gate.localhost:$GATE_PORT:nginx:443" -b "$pjar" \
    -o /dev/null -w '%{http_code}' "$B/api/whoami.txt")" 401
  expect "  … its refresh token" "$(gate-token token --refresh --file "$TOKENS" >/tmp/new 2>&1 && echo taken || echo refused)" refused
  expect "  … its API key" "$(kcode laptop)" 401
  expect "  … its password" "$(login robot robot-showcase)" 401
  expect "the new password" "$(login robot robot-again)" 200
  exit $FAILED
fi

rm -f "$JAR"
c -o /dev/null -X DELETE "$MAIL/messages"

echo "no session"
expect "a page sends to the login page" "$(code "$B/")" 302
loc=$(c -o /dev/null -w '%{redirect_url}' "$B/")
case "$loc" in "$B/auth/?rd="*) expect "  … at /auth/?rd=" ok ok ;; *) expect "  … at /auth/?rd=" "$loc" "$B/auth/?rd=…" ;; esac
expect "an API answers 401" "$(code "$B/api/whoami.txt")" 401
expect "a forged X-Principal-Id changes nothing" "$(code -H 'X-Principal-Id: alice' "$B/api/whoami.txt")" 401
expect "who is logged in: nobody" "$(code -H 'Remote-User: alice' "$B/api/v1/userinfo")" 401
# A body over nginx's 1 MB default (an attached photo): asking gate must not
# hold it to that, or auth_request answers 500.
head -c 2000000 /dev/zero > /tmp/big
expect "a 2 MB upload answers 401, not 500" "$(code -X POST --data-binary @/tmp/big "$B/api/upload")" 401

echo "a program, robot: a person lets it in once"
# The program (gate-token) prints an address and waits for a code. The
# person, in a browser of their own, logs in as robot, allows it, and is
# shown the code on /gate/code; pasted to the program, it is exchanged for
# tokens, the refresh token kept in a file.
rm -f "$pjar" /tmp/said /tmp/code-in "$TOKENS" "$TOKENS.lock"
mkfifo /tmp/code-in
gate-token login --gate "$B" --file "$TOKENS" < /tmp/code-in 2> /tmp/said &
program=$!
exec 3> /tmp/code-in
for _ in $(seq 100); do grep -q "$B/auth/api/oidc/authorization" /tmp/said && break; sleep 0.1; done
url=$(grep -o "$B/auth/api/oidc/authorization[^ ]*" /tmp/said)
expect "the program prints an address at the gate" "$([ -n "$url" ] && echo ok || cat /tmp/said)" ok
pc() { curl -sk --connect-to "gate.localhost:$GATE_PORT:nginx:443" -b "$pjar" -c "$pjar" "$@"; }
to=$(pc -o /dev/null -w '%{redirect_url}' "$url")
case "$to" in "$B/auth/?"*flow_id=*) expect "  … opened, it asks to log in first" ok ok ;;
  *) expect "  … opened, it asks to log in first" "$to" "$B/auth/?…flow_id=…" ;; esac
# What the login page sends: the password with the flow it was opened for.
flow=$(echo "$to" | sed -n 's/.*[?&]flow_id=\([^&]*\).*/\1/p')
expect "  … logged in as robot, sent back to consent" "$(pc -X POST "$B/auth/api/firstfactor" \
  -H 'Content-Type: application/json' \
  -d "{\"username\":\"robot\",\"password\":\"robot-showcase\",\"flow\":\"openid_connect\",\"flowID\":\"$flow\"}" \
  | grep -o '/auth/api/oidc/authorization?\|/consent/openid/decision?' | head -1)" "/auth/api/oidc/authorization?"
flow=$(pc -o /dev/null -w '%{redirect_url}' "$url" | sed -n 's/.*[?&]flow_id=\([^&]*\).*/\1/p')
expect "  … is asked to let it in" "$(pc "$B/auth/api/oidc/consent?flow_id=$flow" | grep -o '"scopes":\[[^]]*\]')" \
  '"scopes":["offline_access","authelia.bearer.authz"]'
back=$(pc -X POST "$B/auth/api/oidc/consent" -H 'Content-Type: application/json' \
  -d "{\"flow_id\":\"$flow\",\"client_id\":\"programs\",\"consent\":true,\"pre_configure\":false}" \
  | sed -n 's/.*"redirect_uri":"\([^"]*\)".*/\1/p' | sed 's/\\u0026/\&/g')
# Authelia answers with a form the browser posts on by itself.
pc "$back" > /tmp/form
expect "  … allows it, and the browser posts to" "$(sed -n 's/.*<form method="post" action="\([^"]*\)".*/\1/p' /tmp/form)" "$B/gate/code"
# What it posts: the code, the issuer, the state (no spaces in any).
set -- $(sed -n 's/.*<input type="hidden" name="\(code\|iss\|state\)" value="\([^"]*\)".*/--data-urlencode \1=\2/p' /tmp/form)
expect "  … that page, without a session: login" "$(pcode -X POST "$@" "$B/gate/code")" 302
shown=$(pc -X POST "$@" "$B/gate/code" | sed -n 's/.*<code id="code">\([^<]*\)<.*/\1/p')
expect "  … with it, shows the code" "$(echo "$shown" | grep -o '^authelia_ac_')" authelia_ac_
echo "$shown" >&3
exec 3>&-
wait $program
expect "the program keeps a refresh token, 0600" \
  "$(grep -c '"refresh_token": "authelia_rt_' "$TOKENS") $(stat -c %a "$TOKENS")" "1 600"

echo "the program on the API with an access token"
token=$(gate-token token --file "$TOKENS")
seen=$(p -H "Authorization: Bearer $token" -H 'X-Principal-Id: mallory' "$B/api/whoami.txt")
expect "X-Principal-Id (client sent mallory)" "$(echo "$seen" | sed -n 's/^principal=//p')" robot
expect "Authorization" "[$(echo "$seen" | sed -n 's/^authorization=//p')]" "[]"
expect "a wrong token on an API" "$(pcode -H "Authorization: Bearer ${token}x" "$B/api/whoami.txt")" 401
expect "a page does not open, to the login page" "$(pcode -H "Authorization: Bearer $token" "$B/")" 302
expect "who is logged in: nobody" "$(pcode -H "Authorization: Bearer $token" "$B/api/v1/userinfo")" 401
expect "its password as HTTP Basic: not taken" "$(pcode -u robot:robot-showcase "$B/api/whoami.txt")" 401
echo "  … the access token ends (10 s in the showcase)"
kept=$(sed -n 's/.*"refresh_token": "\([^"]*\)".*/\1/p' "$TOKENS")
sleep 11
expect "the old one on the API" "$(pcode -H "Authorization: Bearer $token" "$B/api/whoami.txt")" 401
fresh=$(gate-token token --file "$TOKENS")
expect "gate-token refreshes it, no person" "$([ -n "$fresh" ] && [ "$fresh" != "$token" ] && echo new)" new
expect "  … and the API answers robot" "$(p -H "Authorization: Bearer $fresh" "$B/api/whoami.txt" | sed -n 's/^principal=//p')" robot
expect "  … and keeps the new refresh token" "$([ "$(sed -n 's/.*"refresh_token": "\([^"]*\)".*/\1/p' "$TOKENS")" != "$kept" ] && echo new)" new
expect "a password as Basic opens no page" "$(pcode -u alice:alice-showcase "$B/")" 302

echo "the program on the API with a key an admin made"
seen=$(p -H "Authorization: Bearer $(key laptop)" -H 'X-Principal-Id: mallory' "$B/api/whoami.txt")
expect "X-Principal-Id (client sent mallory)" "$(echo "$seen" | sed -n 's/^principal=//p')" robot
expect "Authorization" "[$(echo "$seen" | sed -n 's/^authorization=//p')]" "[]"
expect "its other key, ci" "$(kwho ci)" robot
expect "a page does not open, to the login page" "$(pcode -H "Authorization: Bearer $(key laptop)" "$B/")" 302
expect "who is logged in: nobody" "$(pcode -H "Authorization: Bearer $(key laptop)" "$B/api/v1/userinfo")" 401
expect "a wrong key" "$(pcode -H "Authorization: Bearer gate_$(head -c 32 /dev/urandom | base64 | tr '+/' '-_' | tr -d '=')" "$B/api/whoami.txt")" 401
expect "a key revoked by the admin" "$(kcode old)" 401
expect "a key past its end date" "$(kcode brief)" 401

echo "log in"
expect "wrong password" "$(login alice wrong)" 401
expect "alice" "$(login alice alice-showcase)" 200
expect "  … sent on to the application" "$(c -X POST "$B/auth/api/firstfactor" -H 'Content-Type: application/json' \
  -d '{"username":"alice","password":"alice-showcase"}' | sed -n 's/.*"redirect":"\([^"]*\)".*/\1/p')" "$B/"

echo "what the application sees"
expect "the page" "$(c "$B/" | grep -o 'hello, alice')" "hello, alice"
seen=$(c -H 'X-Principal-Id: mallory' -H 'Authorization: Bearer stolen' "$B/api/whoami.txt")
expect "X-Principal-Id (client sent mallory)" "$(echo "$seen" | sed -n 's/^principal=//p')" alice
expect "Cookie" "[$(echo "$seen" | sed -n 's/^cookie=//p')]" "[]"
expect "Authorization (client sent a Bearer)" "[$(echo "$seen" | sed -n 's/^authorization=//p')]" "[]"
expect "a 2 MB upload reaches the application" "$(code -X POST --data-binary @/tmp/big "$B/api/upload")" 204

echo "who is logged in, for the person's page"
expect "userinfo" "$(c -H 'Remote-User: mallory' "$B/api/v1/userinfo")" \
  '{"sub":"alice","preferred_username":"alice","name":"Alice","email":"alice@example.com","end_session_endpoint":"/auth/logout"}'

echo "mail"
# Registering a passkey starts with a one-time code mailed to the account.
c -o /dev/null -X POST "$B/auth/api/user/session/elevation"
expect "a one-time code mailed to alice" "$(c "$MAIL/search?query=to:alice@example.com" | grep -o '"Subject":"[^"]*Confirm your identity"' | head -1 | cut -d'"' -f4)" "[Authelia] Confirm your identity"

logout() { c -o /dev/null -X POST "$B/auth/api/logout" -H 'Content-Type: application/json' -d '{}'; }

echo "log out"
logout
expect "the API is closed again" "$(code "$B/api/whoami.txt")" 401
expect "userinfo too" "$(code "$B/api/v1/userinfo")" 401

echo "another person"
expect "bob" "$(login bob bob-showcase)" 200
expect "the page" "$(c "$B/" | grep -o 'hello, bob')" "hello, bob"
expect "X-Principal-Id" "$(c "$B/api/whoami.txt" | sed -n 's/^principal=//p')" bob
expect "alice's password is not bob's" "$(logout; login bob alice-showcase)" 401

echo "a person named by her address"
logout
expect "Carol.Smith@Example.com, as she types it" "$(login Carol.Smith@Example.com carol-showcase)" 200
expect "X-Principal-Id" "$(c "$B/api/whoami.txt" | sed -n 's/^principal=//p')" carol.smith@example.com
expect "userinfo" "$(c "$B/api/v1/userinfo" | grep -o '"sub":"[^"]*"')" '"sub":"carol.smith@example.com"'
logout

echo "a person sets her own password, by mail"
# The way an account made by an admin becomes the person's own: the admin's
# password is never told, the person resets it from the login page.
link=$(reset_link carol.smith@example.com)
expect "a link mailed to her" "$(echo "$link" | grep -o '/auth/reset-password/step2?token=' )" /auth/reset-password/step2?token=
expect "  … followed, she sets a new one" "$(set_password "$link" carol-own-password)" 200
expect "  … the old one no longer opens" "$(login carol.smith@example.com carol-showcase)" 401
expect "  … her own does" "$(login carol.smith@example.com carol-own-password)" 200
logout
# A session of hers that stays open: removed, she is to lose it (demo.sh accounts).
rm -f /jar/carol
expect "  … a session kept open" "$(carol -X POST "$B/auth/api/firstfactor" -H 'Content-Type: application/json' \
  -d '{"username":"carol.smith@example.com","password":"carol-own-password"}')" 200

echo "accounts and keys from the application's own page (/gate/api/)"
expect "without a session" "$(pcode "$B/gate/api/accounts")" 401
expect "  … with X-Principal-Id and Remote-User forged" "$(pcode -H 'X-Principal-Id: alice' -H 'Remote-User: alice' "$B/gate/api/accounts")" 401
expect "  … with robot's API key" "$(pcode -H "Authorization: Bearer $(key laptop)" "$B/gate/api/accounts")" 401
expect "  … with robot's OAuth token" "$(pcode -H "Authorization: Bearer $(gate-token token --file "$TOKENS")" "$B/gate/api/accounts")" 401
login bob bob-showcase >/dev/null
expect "bob, who is no admin" "$(admin GET accounts)" 403
logout
login alice alice-showcase >/dev/null
expect "alice, who is one, lists the accounts" "$(admin GET accounts)" 200
expect "  … by name" "$(grep -o '"name":"[^"]*","email"' /tmp/said | cut -d'"' -f4 | tr '\n' ' ')" "alice bob carol.smith@example.com robot "
expect "  … a key's name and end, no hash" "$(grep -c '"name":"laptop","made":' /tmp/said) $(grep -Ec 'argon2|sha256|gate_' /tmp/said)" "1 0"
expect "adds Erin@Example.com" "$(admin POST accounts '{"name":"Erin@Example.com","display_name":"Erin"}')" 201
expect "  … again" "$(admin POST accounts '{"name":"erin@example.com"}')" 409
expect "  … bob's email as a name" "$(admin POST accounts '{"name":"bob@example.com"}')" 409
expect "    … says why" "$(said detail | grep -o 'the email of another account, bob')" "the email of another account, bob"
expect "  … a name with a space" "$(admin POST accounts '{"name":"e rin","email":"e@example.com"}')" 400
expect "  … as a form from another site would" "$(code -X POST -H 'Content-Type: text/plain' -d '{"name":"x@example.com"}' "$B/gate/api/accounts")" 415
link=$(reset_link erin@example.com)
expect "erin sets her password from the mail" "$(set_password "$link" erin-own-password)" 200
rm -f /jar/erin
erin() { curl -sk --connect-to "gate.localhost:$GATE_PORT:nginx:443" -b /jar/erin -c /jar/erin -o /dev/null -w '%{http_code}' "$@"; }
expect "  … and logs in" "$(erin -X POST "$B/auth/api/firstfactor" -H 'Content-Type: application/json' \
  -d '{"username":"erin@example.com","password":"erin-own-password"}')" 200
expect "alice makes her a key, ci" "$(admin POST accounts/erin%40example.com/keys '{"name":"ci","days":30}')" 201
ci=$(said key)
bearer() { pcode -H "Authorization: Bearer $1" "$B/api/whoami.txt"; }
expect "  … it passes an API" "$(bearer "$ci")" 200
expect "  … removed" "$(admin DELETE accounts/erin%40example.com/keys/ci)" 204
expect "  … it passes no more" "$(bearer "$ci")" 401
expect "  … removed again" "$(admin DELETE accounts/erin%40example.com/keys/ci)" 404
admin POST accounts/erin%40example.com/keys '{"name":"laptop"}' >/dev/null
laptop=$(said key)
expect "another key of hers, and her session" "$(bearer "$laptop") $(erin "$B/api/whoami.txt")" "200 200"
# A second browser of hers, left open and not used while she is gone.
erin2() { curl -sk --connect-to "gate.localhost:$GATE_PORT:nginx:443" -b /jar/erin2 -c /jar/erin2 -o /dev/null -w '%{http_code}' "$@"; }
rm -f /jar/erin2
erin2 -X POST "$B/auth/api/firstfactor" -H 'Content-Type: application/json' \
  -d '{"username":"erin@example.com","password":"erin-own-password"}' >/dev/null
expect "  … and one in a second browser" "$(erin2 "$B/api/whoami.txt")" 200
expect "alice removes erin" "$(admin DELETE accounts/erin%40example.com)" 204
sleep 1
expect "  … her key, and her session" "$(bearer "$laptop") $(erin "$B/api/whoami.txt")" "401 401"
expect "alice adds erin again" "$(admin POST accounts '{"name":"erin@example.com"}')" 201
sleep 1
expect "  … the second browser's old session" "$(erin2 "$B/api/whoami.txt")" 401
admin DELETE accounts/erin%40example.com >/dev/null
expect "alice removes alice" "$(admin DELETE accounts/alice)" 409

exit $FAILED
