# notifier

The alert path: one Redis stream in, one message out, to Telegram, to mail, or
to both. A service that would otherwise `log.Printf` a failure and move on
publishes an `ops.Event` (`github.com/jurasikasan/units/shared/ops`) on
`ops_events`; the notifier turns it into a message on a phone and in a
mailbox. When the failure is over, an event of severity `resolved` for the same
service and stage says so: "X down" is followed by "X back", not by silence.

It is deliberately the dumbest service around: no LLM, no database, nothing it
watches. An alert that travels through the system it reports on cannot report
that system's death.

**Requires** Redis (the stream), and for each channel turned on: outbound
HTTPS to the Telegram Bot API, an SMTP server.

## Showcase

```bash
cd showcase && docker compose up --build --exit-code-from demo
```

Two notifiers, each on its own Redis: `both` sends to a fake Telegram (it
prints what it receives) and to mailpit, and runs as two copies on one stream;
`mail_only` sends to mailpit alone.
`demo.sh` publishes the same failure for three documents and then its
recovery to the first, one failure to the second, and checks what arrived:

- Telegram: one `showcase 🟢 started` for the two copies, one `🔴 ingest / parse` for all three
  (repeats are folded), then `✅ ingest / parse` with `(2 more of the failure
  were folded and not sent)`; nothing from `showcase-mail`.
- Mailbox: the same three from `showcase`, the first line of each as the
  subject, and `showcase-mail`'s start and failure.

It ends with `PASS`, or `FAIL:` and what is missing. To send to a real chat
instead, put `TELEGRAM_TOKEN` and `TELEGRAM_CHAT_ID` in `showcase/.env` along
with an empty `TELEGRAM_API_BASE=`.

## Behaviour

- One message at start (`<name> 🟢 started (<version>)`), so a crash loop is
  loud and a dead notifier goes quiet. However many copies start, one tells
  it: the first to set `notifier:started:<name>:<version>` in Redis, which
  lives for `NOTIFIER_START_WINDOW` (1m). A restart of the same version
  within that minute is not told again; `NOTIFIER_START_WINDOW=0` tells every
  start, as before.
- Events are read through the consumer group `notifier_group`, created from the
  start of the stream: what was published while the notifier was down still
  arrives.
- Several copies may read one stream, each event sent once. Each reads under
  its own consumer name (`NOTIFIER_CONSUMER`, the host name by default). At
  start and every half `NOTIFIER_CLAIM_IDLE` (1m) a copy claims (XAUTOCLAIM)
  every message pending longer than that with any consumer, and sends it: what
  a stopped copy read and did not send is sent by another. Keep the idle time
  above the slowest send, or a slow send can be claimed and sent twice. `0`
  turns claiming off.
- Every message is acknowledged after its send, sent or refused. A malformed
  event or a refused send is logged and dropped rather than redelivered
  forever.
- Repeats are folded: one message per service, stage and reason within the
  cooldown, and the next one says how many were suppressed. The folds are kept
  in Redis (`notifier:fold:<service>|<stage>`, gone ten cooldowns after the
  last send), changed by Lua scripts, so copies fold into one count and a
  restart keeps them. When Redis cannot be asked, the event is sent.
- Only `error` events by default; `warn` with `NOTIFIER_MIN_SEVERITY=warn`.
- A `resolved` event is always sent, whatever the minimum severity, with ✅
  and how many repeats of the failure were folded and not told. It ends the
  fold of its service and stage (every reason), so the next failure there is
  sent at once, by whichever copy reads it. A recovery is sent even when no
  failure was seen.
- Every message goes to every channel turned on. One channel refusing does not
  keep it from the other; the refusal is logged with the channel's name and the
  message dropped, like any refused send.
- Mail is plain text, UTF-8, quoted-printable: the first line of the message
  is the subject, the whole message the body. Port 465 is TLS from the start;
  on any other port STARTTLS is used when the server offers it. With
  `SMTP_USER` set the password goes only over TLS (localhost excepted); an
  error names the step and the server's answer, never the password.
- Plain text, no `parse_mode`: failure reasons are written by other services,
  and plain text cannot be malformed.
- The bot token is in the request URL, so a transport error is logged by type
  only, never as the raw error.

## Configuration

| variable | default | |
|---|---|---|
| `NOTIFIER_NAME` | required | the label every message starts with, e.g. `agent@home` |
| `TELEGRAM_TOKEN` | | bot token; with `TELEGRAM_CHAT_ID` turns Telegram on |
| `TELEGRAM_CHAT_ID` | | where Telegram messages go |
| `SMTP_HOST` | | the mail server; with `SMTP_FROM` and `SMTP_TO` turns mail on |
| `SMTP_PORT` | `587` | `465` for TLS from the start |
| `SMTP_USER` | | AUTH PLAIN as this user; empty, no AUTH |
| `SMTP_PASSWORD` | | |
| `SMTP_FROM` | | the sender address |
| `SMTP_TO` | | recipients, comma-separated |
| `REDIS_ADDR` | `localhost:6379` | |
| `NOTIFIER_COOLDOWN` | `15m` | how long repeats of one failure are folded |
| `NOTIFIER_MIN_SEVERITY` | `error` | `warn` to get warnings too |
| `NOTIFIER_CONSUMER` | the host name | this copy's consumer name in `notifier_group`; unique per copy |
| `NOTIFIER_CLAIM_IDLE` | `1m` | a message pending this long with another copy is taken over; `0`, never |
| `NOTIFIER_START_WINDOW` | `1m` | one start message per name and version within it; `0`, every copy tells its own |
| `TELEGRAM_API_BASE` | `https://api.telegram.org` | another API root, for tests and the showcase |

At least one channel is required. A half-configured one (a token without a
chat, a host without recipients) stops the notifier at start rather than
leaving that channel silently off.

## Image

Built from this directory. From another compose file, pinned to a tag:

```yaml
notifier:
  build: https://github.com/jurasikasan/units.git#notifier/v0.1.0:notifier
```

## Checks

```bash
bash check.sh   # build + vet + fmt + manifest + lint + test
```
