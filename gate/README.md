# gate

The door in front of applications. A person logs in on a page at `/auth`;
nginx asks before serving anything protected whether the request carries a
session, or a program's token; the application behind gets one header,
`X-Principal-Id`, and never sees a password, a cookie or a token.

Almost none of it is our code. Accounts, sessions, the login page, passkeys
and programs' tokens are [Authelia](https://www.authelia.com) (Apache-2.0);
the asking is nginx `auth_request`. The unit is the configuration that makes
the two one contract: an image with Authelia's configuration rendered from
the environment, and nginx snippets a site includes. Ours is a small client
for programs, `client/gate-token`, and `gate-keys`, which checks programs'
API keys and lets an admin make and remove accounts and keys, things
Authelia has not (see [API keys](#api-keys) and [Accounts](#accounts)).

## Showcase

```bash
cd showcase
docker compose up -d --wait
docker compose run --rm demo
```

Authelia with Redis for sessions, Mailpit catching its mail, nginx with a
self-signed certificate, and a page behind it that says hello to whoever
passed. A one-shot `seed` makes the accounts: alice and bob, people,
carol.smith@example.com, a person named by her address, and robot, a
program's, with four API keys an admin made: `laptop` and `ci`, `old`
(revoked at once) and `brief` (it ends in some 9 s). The demo walks through
with curl, and with `client/gate-token` as the program; the person who lets
it in is curl too:

```
no session
  a page sends to the login page             302
  an API answers 401                         401
  a forged X-Principal-Id changes nothing    401
  who is logged in: nobody                   401
  a 2 MB upload answers 401, not 500         401
a program, robot: a person lets it in once
  the program prints an address at the gate  ok
    … opened, it asks to log in first      ok
    … logged in as robot, sent back to consent /auth/api/oidc/authorization?
    … is asked to let it in                "scopes":["offline_access","authelia.bearer.authz"]
    … allows it, and the browser posts to  https://gate.localhost:8443/gate/code
    … that page, without a session: login  302
    … with it, shows the code              authelia_ac_
  the program keeps a refresh token, 0600    1 600
the program on the API with an access token
  X-Principal-Id (client sent mallory)       robot
  Authorization                              []
  a wrong token on an API                    401
  a page does not open, to the login page    302
  who is logged in: nobody                   401
  its password as HTTP Basic: not taken      401
  … the access token ends (10 s in the showcase)
  the old one on the API                     401
  gate-token refreshes it, no person         new
    … and the API answers robot            robot
    … and keeps the new refresh token      new
  a password as Basic opens no page          302
the program on the API with a key an admin made
  X-Principal-Id (client sent mallory)       robot
  Authorization                              []
  its other key, ci                          robot
  a page does not open, to the login page    302
  who is logged in: nobody                   401
  a wrong key                                401
  a key revoked by the admin                 401
  a key past its end date                    401
log in
  wrong password                             401
  alice                                      200
    … sent on to the application           https://gate.localhost:8443/
what the application sees
  the page                                   hello, alice
  X-Principal-Id (client sent mallory)       alice
  Cookie                                     []
  Authorization (client sent a Bearer)       []
  a 2 MB upload reaches the application      204
who is logged in, for the person's page
  userinfo                                   {"sub":"alice",…,"end_session_endpoint":"/auth/logout"}
mail
  a one-time code mailed to alice            [Authelia] Confirm your identity
log out
  the API is closed again                    401
  userinfo too                               401
another person
  bob                                        200
  the page                                   hello, bob
  X-Principal-Id                             bob
  alice's password is not bob's              401
a person named by her address
  Carol.Smith@Example.com, as she types it   200
  X-Principal-Id                             carol.smith@example.com
  userinfo                                   "sub":"carol.smith@example.com"
a person sets her own password, by mail
  a link mailed to her                       /auth/reset-password/step2?token=
    … followed, she sets a new one         200
    … the old one no longer opens          401
    … her own does                         200
    … a session kept open                  200
accounts and keys from the application's own page (/gate/api/)
  without a session                          401
    … with X-Principal-Id and Remote-User forged 401
    … with robot's API key                 401
    … with robot's OAuth token             401
  bob, who is no admin                       403
  alice, who is one, lists the accounts      200
    … by name                              alice bob carol.smith@example.com robot
    … a key's name and end, no hash        1 0
  adds Erin@Example.com                      201
    … again                                409
    … bob's email as a name                409
      … says why                         the email of another account, bob
    … a name with a space                  400
    … as a form from another site would    415
  erin sets her password from the mail       200
    … and logs in                          200
  alice makes her a key, ci                  201
    … it passes an API                     200
    … removed                              204
    … it passes no more                    401
    … removed again                        404
  another key of hers, and her session       200 200
    … and one in a second browser          200
  alice removes erin                         204
    … her key, and her session             401 401
  alice adds erin again                      201
    … the second browser's old session     401
  alice removes alice                        409
```

It ends logged in again; `docker compose restart gate` and then
`docker compose run --rm demo session` show the session, the program's
refresh token and its API key outlive the restart. An admin revokes one of
robot's keys, and the rest of robot passes as before:

```bash
docker compose exec gate gate-user key list robot
docker compose exec gate gate-user key remove robot ci
docker compose run --rm demo keys
```

```
an admin revoked robot's ci key
  ci on the API                              401
    … its other key, laptop                robot
    … its OAuth token                      robot
    … its session                          robot
```

Then, as an admin would, with the file Authelia has rewritten since
carol's reset:

```bash
docker compose exec gate sh -c 'echo dave-showcase | gate-user add dave@example.com'
docker compose exec gate gate-user remove carol.smith@example.com
docker compose exec gate gate-user remove robot
docker compose run --rm demo accounts
```

```
accounts an admin changed after the walk
  dave, added after Authelia rewrote the file 200
    … X-Principal-Id                       dave@example.com
  carol removed: her open session            401
    … and she logs in no more              401
  robot removed: the token it holds          401
    … and one refreshed after              401
    … and its API key                      401
```

And robot made again, which finds nothing of the old one alive:

```bash
docker compose exec gate sh -c 'echo robot-again | gate-user add robot robot@example.com'
docker compose run --rm demo again
```

```
robot made again, with nothing of the old one
  the session the old one left open          401
    … its refresh token                    refused
    … its API key                          401
    … its password                         401
  the new password                           200
```

In a browser: https://gate.localhost:8443/, `alice` / `alice-showcase` or
`bob` / `bob-showcase`, `carol.smith@example.com` / `carol-showcase`; a program's is `robot` / `robot-showcase` (showcase passwords, in `showcase/compose.yaml`). The certificate is
self-signed, so the browser asks first. Mail lands in Mailpit,
http://localhost:8025. `GATE_PORT` and `MAILPIT_PORT` move the ports.

`./check.sh` builds, vets and tests `gate-keys`, validates the
configuration, holds `unit.yaml`, and runs the demo, the restart, the
admin's keys and accounts, and `gate-user` beside the HTTP door, on free
ports.

## The contract

- `X-Principal-Id` is the **username** of whoever passed. A value a client
  sends under that name is replaced, always. A username is lowercase, and
  may be an address (`carol.smith@example.com`); whether an application asks
  its people to be named so is the application's to say, not gate's. Logging
  in takes the name in any case, and what passes on is the lowercase one.
- Neither `Cookie` nor `Authorization` travels past the gate.
- A page without a session is sent to the login page and comes back after
  it; a login started on the login page itself ends in the application, at
  `GATE_URL/`. An API answers a plain 401.
- A program is a principal like a person: an account of its own, and behind
  the gate `X-Principal-Id` is that account's name. It passes on API paths
  only (`api.conf`), with a Bearer: an API key an admin made for the
  account, or a short-lived access token (see [Programs](#programs)). Only
  a session opens a page or userinfo; an `Authorization` header there is
  not looked at.
- Who is logged in is told to the person's own page, not to the
  application: where the site includes `userinfo.conf`, OpenID Connect's
  UserInfo claims (`sub` and `preferred_username` the username, `name`,
  `email`) and, beside them, `end_session_endpoint`, OIDC's name for where
  logging out happens (Authelia's `/auth/logout`). Without a session, 401.

## Putting it in front of an application

The site's nginx includes the snippets in `nginx/` (mounted at, say,
`/etc/nginx/gate/`) and reaches the unit as `gate`: the login page and
pages' check at `:9091` (Authelia), an API's check at `:9092` (`gate-keys`,
which passes all but API keys on to Authelia, and answers `/gate/api/`):

```nginx
server {
    listen 443 ssl;
    resolver 127.0.0.11 valid=1s;               # the site's DNS; Docker's here
    include /etc/nginx/gate/authz.conf;          # once per server

    location /auth { include /etc/nginx/gate/portal.conf; }
    location = /gate/code { include /etc/nginx/gate/code.conf; }
    location = /api/v1/userinfo { include /etc/nginx/gate/userinfo.conf; }
    location /gate/api/ { include /etc/nginx/gate/admin.conf; }   # optional: an admin's page
    location /api/ { include /etc/nginx/gate/api.conf;  set $app app; proxy_pass http://$app; }
    location /     { include /etc/nginx/gate/page.conf; set $app app; proxy_pass http://$app; }
}
```

The snippets name gate through a variable, so nginx looks it up as requests
come rather than once at start, and gate recreated on another address is
found there without restarting nginx. That needs a `resolver` in the site,
which knows its own DNS; without one, nginx cannot reach gate and every
protected request fails. `valid=` is how long an answer is kept: for that
long after gate moves, requests still go to its old address, so keep it
short (a second costs one lookup a second). The
application is best named the same way, for the same reason. A `proxy_pass`
with a variable passes the request's path as it is, so a prefix to strip
takes a `rewrite … break`.

`userinfo.conf` answers from nginx alone: the claims come from Authelia's
answer to the session check, and a value that would break the JSON (a
quote, a backslash; `gate-user` makes none) is refused with a 500 rather
than escaped.

A location that includes `page.conf` or `api.conf` takes its
`proxy_set_header` lines from there; nginx does not merge them with the
server's.

How large a body may be is the protected location's own
`client_max_body_size` (nginx's default is 1 MB). The check is not held to
it: the subrequest gets no body and takes any size, since nginx would
otherwise answer a larger one with 413 there, and `auth_request` turns that
into 500.

## Programs

A program (a script, an agent, this repo's Claude) gets an account, as a
person does, named for it:

```bash
docker compose run --rm gate gate-user add claude-units claude-units@example.com < password.txt
```

It can do what that account steers and nothing else; applications cannot
tell it from a person and need not. It does not send the password, though.
It holds either an [API key](#api-keys) an admin made for the account, set
up once and good until its end date, or OAuth tokens a person let it have
once, refreshed by it as they end.

### API keys

```bash
docker compose exec gate gate-user key add claude-units laptop --days 90 > key.txt
curl -H "Authorization: Bearer $(cat key.txt)" https://site.example/api/…
docker compose exec gate gate-user key list [claude-units]
docker compose exec gate gate-user key remove claude-units laptop
```

A key is `gate_` and 32 random bytes in base64url, so a person or a secret
scanner can tell one. `key add` prints it on stdout once, and the end date on
stderr; gate keeps only its SHA-256 (`/data/keys.json`), never the key. An
account may hold several, each named (`laptop`, `ci`; lowercase letters,
digits, `.`, `_`, `-`) and each with its end: `--days N`, 90 unless said, a
fraction of a day too. `key list` shows account, name, made and end, never
a key; when a key was last used is not kept, since that would be a write on
every request. A key is for an account that exists; there is none for one
that does not.

A key passes on API paths only (`api.conf`), as a token does, and behind
the door `X-Principal-Id` is its account's name. It stops passing when it is
removed (`key remove`), when its end date comes, and when its account is
removed from `users.yml` or has `disabled: true` there. Removing one key
touches nothing else of the account: its other keys, its sessions, its
tokens pass as before. `gate-user remove` revokes the account's keys with
it, so that an account made again under the name does not find them alive.

The check is gate's own, `gate-keys`, where nginx's `auth_request` asks an
API (`authz.conf`, `gate:9092`). A Bearer that starts with `gate_` it
answers itself: 200 with `Remote-User` (and `Remote-Name`, `Remote-Email`,
`Remote-Groups`), the headers Authelia gives, or 401. Anything else, a
session, an OAuth token, Basic, it passes on to Authelia's authz endpoint
as it came and relays the answer. So a key costs a SHA-256 and a lookup
(about a microsecond), never argon2, and Authelia never sees it: a wrong key
counts toward no one's failed-login lockout. It reads `keys.json` and
`users.yml` again when either changes, and while it cannot read one, no key
passes.

`gate-keys` runs in gate's image as the container's first process, with
Authelia as its child: one service still, and if either stops the
container does.

### OAuth tokens

A person lets the program in once, and from then on it holds tokens:

```bash
gate-token login --gate https://site.example --file ~/.config/claude-units/gate.json
curl -H "Authorization: Bearer $(gate-token token --file ~/.config/claude-units/gate.json)" https://site.example/api/…
```

1. `login` prints an address at the gate and waits for a code.
2. A person opens it in any browser, logs in **as the program's account**
   (its password stays with the person), and allows the program in. When
   the browser is logged in as someone else already, the page greets them:
   **Switch user** there logs in anew and comes back to the question.
   **Logout** does not: Authelia forgets the program's request, the next
   login ends in the application, and the address is to be opened again.
3. The browser lands on the site's `/gate/code` (`code.conf`), a page that
   shows the code; the person pastes it to the program and logs out.
4. The program exchanges the code for an access token and a refresh token
   and keeps them in the file it was told (`0600`).
5. `token` prints the access token, and when it is near its end gets a new
   one with the refresh token, with no person. Each refresh also gives a new
   refresh token, kept in the file; the old one is refused from then on, and
   using it again revokes what was made from it. So a file is one program's,
   and `gate-token` locks it while refreshing.

`client/gate-token` is Python's standard library only: copy it where the
program runs, or import it and call `access_token(path)`. `GATE_URL`,
`GATE_TOKEN_FILE`, `GATE_CACERT` and `GATE_CONNECT_TO` stand in for its
flags.

Underneath is OAuth 2.0's authorization code grant with PKCE, a pushed
authorization request and `form_post`, from gate's own Authelia, for one
public client, `programs`: who a token speaks for is the account that
allowed it, not the client. It is the one route Authelia 4.39 leaves: a
token passes the door (scope `authelia.bearer.authz`) only from a client
that is PKCE + PAR + `form_post` with explicit consent; the device flow may
not hold that scope, and a `client_credentials` token passes with no
`Remote-User`. The code is shown on a page, not sent to the program,
because the program has no listener and maybe no browser. A code without
the program's PKCE verifier is worth nothing, is good for ten minutes and
once, and the page shows it only with a session.

Any account can let a program in this way, a person's own too: the tokens
then speak for that person. Taking a program out is deleting its account
(`gate-user remove`): its tokens, refreshed or not, and its keys no longer
pass the door.
Authelia still trades its refresh token for a new access token; that token
is refused at the door like the old one, and both are dropped if an account
is ever made under that name again.

Where an application names its people by address, a program's account can
be an address too, a real one: `team+mediacore-adapter@example.com` lands in
the mailbox of the people who answer for it.

How long tokens live is the deployment's: `GATE_TOKEN_LIFESPAN` (access,
10 minutes) and `GATE_REFRESH_LIFESPAN` (refresh, 30 days). A program that
refreshes within that time keeps going; one that sleeps longer is let in
again by a person.

### HTTP Basic, by a deployment's choice

`GATE_API_BASIC=true` lets a program also pass APIs with its account's
password as HTTP Basic (`curl -u name:password`), as gate did before tokens.
It is off unless said, and what it costs is why: the password travels on
every request and is checked every time (argon2, some 45 ms); three wrong
ones in two minutes refuse the account for five, even with the right one;
nothing expires. Pages never take it.

## Configuration

| Variable | |
|---|---|
| `GATE_DOMAIN` | the session cookie's domain, e.g. `gate.localhost` |
| `GATE_URL` | the site's public https base, port included, e.g. `https://gate.localhost:8443`; the login page is at `GATE_URL/auth` |
| `GATE_REDIS_HOST` | Redis for sessions, port 6379 |
| `GATE_SMTP_ADDRESS` | where mail goes, e.g. `submission://smtp.example.com:587` |
| `GATE_SMTP_SENDER` | the From of every mail, e.g. `gate <gate@example.com>` |
| `GATE_SMTP_USERNAME`, `GATE_SMTP_PASSWORD` | the relay's login, when it asks for one |
| `GATE_TOKEN_LIFESPAN` | a program's access token, `10m` unless said |
| `GATE_REFRESH_LIFESPAN` | a program's refresh token, `30d` unless said |
| `GATE_ADMINS` | account names, comma separated, who may manage accounts and keys [over HTTP](#accounts-from-a-page); unset, nobody |
| `GATE_API_BASIC` | `true`: programs may also pass APIs with a password as HTTP Basic; off unless said |

API keys need no variable: they are made by an admin, with their end date,
and kept in `/data`.

Authelia refuses a login URL that is not https, so even a local run has a
certificate; it also refuses a mail server without STARTTLS. The showcase
gives Mailpit a self-signed certificate and tells Authelia, with its own
`AUTHELIA_NOTIFIER_SMTP_TLS_SKIP_VERIFY`, not to check it; a deployment
leaves that out.

## Accounts

An admin makes and removes them; nobody signs up. Authelia does not start
without one, so the first is made before the first start, and more any time
after; the password comes on stdin:

```bash
docker compose run --rm gate gate-user add alice alice@example.com "Alice" < password.txt
docker compose run --rm gate gate-user add carol.smith@example.com "Carol Smith" < password.txt
docker compose run --rm gate gate-user remove carol.smith@example.com
docker compose run --rm gate gate-user list
```

A name is lowercase letters, digits, `.`, `_`, `+`, `-`, or an address,
and then the email may be left out: it is the name. Authelia notices the
file change on its own; a removed person's open session and a removed
program's tokens stop passing at the next request.

The password an admin sets need not be told to anyone: the person clicks
"Reset password?" on the login page, gets a link by mail, and sets their own
(or adds a passkey once logged in). A person who forgot theirs does the same.

While an account is gone nothing of it passes, but Authelia keeps by name
what it had: open sessions, programs' OAuth tokens (renewed even then),
passkeys and second factors, a password reset begun. All of that is dropped
when an account is made under the name again, whoever took the old one out
and however, so a name may be used again and starts clean. The log of logins
stays, and so does a ban. For this gate reads Authelia's sessions in Redis
and its database directly, as the image's version lays them out
(`internal/leftovers`; `check.sh` holds it to them), and when it cannot, it
makes no account and says why: past Authelia's first start, adding an
account needs Redis up.

An email that is another account's name, or a name that is another
account's email, is refused, in any case of letters. Authelia, searching
names case-insensitively, does not start on such a `users.yml`, and it reads
the file for that only when it starts: the mistake would sleep until the
next restart and then take the door down. Two accounts may share an email
that is no one's name.

Authelia writes `/data/users.yml` too, whenever someone changes their
password, in its own layout; `gate-user` reads the file as it finds it.
Authelia also misses a change that comes within half a second or so of the
one before, so `gate-user` waits until the file has been still for two
seconds before it writes; a hand edit should wait as well. Changes take
turns under a lock (`users.yml.lock`), `gate-user`'s and the page's alike, so
one made right after another takes some two seconds.

### Accounts from a page

What `gate-user` does, over HTTP, for a page the application draws itself.
The site includes `admin.conf` at `/gate/api/`, that path and no other:

| Request | Answer |
|---|---|
| `GET /gate/api/accounts` | 200 `{"accounts":[{"name","email","display_name","keys":[{"name","made","ends"}]}]}`, sorted by name |
| `POST /gate/api/accounts` `{"name","email"?,"display_name"?}` | 201, the account; the email may be left out when the name is an address |
| `DELETE /gate/api/accounts/{name}` | 204; its keys go with it |
| `POST /gate/api/accounts/{name}/keys` `{"name","days"?}` | 201 `{"name","made","ends","key"}`, the one time the key is shown; 90 days unless said |
| `DELETE /gate/api/accounts/{name}/keys/{key}` | 204; that key and no other |

`{name}` is percent-encoded (`carol.smith%40example.com`). An account is
made with a random password nobody sees; the person sets theirs by "Reset
password?". No password and no hash is in any answer, and nothing is
cached (`no-store`).

A refusal is `application/problem+json`, its `detail` for a person to read:
400 a field is wrong (one not in the table, too, such as a password), 401 no
session, 403 not an admin, 404 no such account or key, 409 the name is
taken, or clashes with another account's email, 415 a body that is not
`application/json`, 502 Authelia could not be asked.

Who may is `GATE_ADMINS`, names of accounts, and nothing else; unset, the
door is closed to everyone. Only a session counts: an API key or a token
does not pass, so a leaked key cannot make itself another. gate asks
Authelia about the session itself and takes no header's word for it, since
its port is open to every container on its network. An admin cannot remove
their own account (409), and nobody the last one. Another site cannot post
here from an admin's browser: a POST is `application/json` only, and a
browser asks before sending that, or a DELETE, across sites, and is not
allowed.

## State

| Path | What |
|---|---|
| `/data/users.yml` | accounts: username, display name, email, argon2 hash |
| `/data/keys.json` | programs' API keys: account, name, made, ends, the key's SHA-256 (`gate-keys`; `keys.json.lock` beside it) |
| `/data/db.sqlite3` | passkeys, second factors, failed-login records, programs' tokens; the sensitive columns encrypted with the storage key |
| `/secrets/` | the session, storage and reset keys, the token signing key and HMAC secret, made on the first start |

`/data` and `/secrets` are backed up and restored together: Authelia refuses
to start on a database made with another storage key. Sessions are in Redis
and need no backup: losing them logs everyone out, nothing more.
