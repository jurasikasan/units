# devices/communications/sip_phone

What it promises is `CONTRACT.md`; this file is for working inside it.

- `internal/call` — the SIP side: dial, inbound INVITEs and answer, the dialog
  until it ends, listen, press and hangup, and the call events. Early media of an
  outbound call (a 180/183 with SDP) starts the far end's audio before the
  answer; `reason.go` reads the far end's Reason header for `ended`. sipgo's dialog client
  and server; the end reasons are mapped in one place. On answer it opens the call's audio_in and forwards
  what arrives — 48 kHz L16 downsampled to 8 kHz — onto the call's RTP leg,
  filling the leg with silence while audio_in is quiet (CONTRACT §2.2); one sender (SSRC) at
  a time, the next taking over once the current one has been quiet for the same 60 ms, and mirrors the far end's audio out to the `listen` destination.
- `internal/audioin` — the per-call UDP receiver on a port from
  `AUDIO_IN_PORT_MIN`..`AUDIO_IN_PORT_MAX`: one listener, big-endian L16, and
  a socket buffer wide enough for a full 1932-byte frame (a 12-byte RTP header
  plus 960 int16 samples).
- `internal/device` — the calls together, as the contract's tools see them; a
  call's audio_in closes before its `ended` goes out.
- `internal/rtp` — the per-call
  `Session` owns the socket, symmetric RTP and the inbound loop; `Out` is the
  `listen` egress — one destination, its own sequence, its SSRC, the timestamp
  on the far end's media time, packets held briefly when it falls behind the call;
  `dtmf.go` holds a key on the line, RFC 4733 events or in-band tones.
- `internal/farend` — the far end of the tests: an in-process sipgo UA whose
  script is picked by the number dialled, and `Caller`, which calls phone as a
  trunk does. check.sh needs no docker, so sipp is for
  whole-stack runs only.

## Inbound calls (contract revision 4, §2.6, §6.1)

An INVITE gets `100`, `180` and `phone.call.incoming`, then rings until
`answer` (`200` with one G.711, the first of PCMA/PCMU in the offer's order),
`hangup` (`603`), the caller's CANCEL (`487`) or `INBOUND_ANSWER_TIMEOUT`
(`480`). Before ringing: `403` from a source outside `SIP_INBOUND_ALLOW` (IPs and CIDRs), `503`
at `PHONE_MAX_CALLS` (outbound and inbound together), `488` for an offer with
no G.711 — none of them with events. From `answered` on it is the same call as
an outbound one; no inbound RTP for `RTP_IDLE_TIMEOUT` ends it `failed`.

The whole call runs inside sipgo's INVITE handler, on purpose: sipgo terminates
an INVITE transaction whose handler returns before a final response, which
would kill every ringing call at once.

## Early media and the far end's Reason (contract revision 6, §2.3.1, §3)

An outbound call's first 180/183 is `ringing`, with `kind`, `early_media` and
`ringing_at`. A 180/183 whose SDP phone can use brings media up then: the
session takes the provisional's address and codec (`rtp.Session.EarlyMedia`),
the read loop that mirrors to `listen` starts, and `listen` is allowed. The
read loop is started once per call (`Call.readOnce`), so the 200 OK only
re-points the session (`Answered`: same address keeps the symmetric-RTP latch,
a new one is followed) and the listener's stream goes on with the same SSRC,
sequence and timestamp. The codec is atomic in the session because the read
loop may already be running when the answer changes it. Early media that comes
up after a `ringing` without it is `progress`, once. Nothing goes to the far
end before the answer: `audio_in` and the silence fill start with `answered`.

`ended` carries `q850_cause`/`q850_text` and `sip_reason_cause`/`sip_reason_text`
from the far end's Reason header on its BYE (found by SIP Call-ID before the
dialog is ended), its CANCEL of an inbound call (a CANCEL callback registered
before sipgo's own), or its final response; absent when it sent none.

sipgo's `WaitAnswer` stops after more than 10 responses to one INVITE; a
carrier refreshing its 183 through a long announcement sends more. `run`
calls it again while the last response was provisional and the ring timeout
has not run out: it checks the limit before reading, so it reads on from the
same transaction and loses nothing (`EarlyMediaRefreshed`: a 180, then twenty
183s, then the answer). sipgo names the limit only in its error's text; the
test fails if that text changes.

`internal/farend` plays the early-media far end in the tests:
`EarlyMediaThenAnswer` (183 with SDP, a 425 Hz tone for 1 s, 200 OK moving the
media to another port and PCMU, a 1000 Hz tone, BYE with a Q.850 Reason),
`RingThenAnswer` (a plain 180), `RingThenEarlyMedia` (180, then 183 with
SDP) and `EarlyMediaRefreshed` (180, twenty 183s, the answer). The showcase does not show early media: its far end is another line,
and a line never plays before it answers.

## sip_call_id (contract revision 10, §3)

`publish` adds the dialog's SIP Call-ID to every event once the call has one:
outbound it is set in `run` as soon as the INVITE is out, before `WaitAnswer`;
inbound before `incoming`. Every goroutine that publishes starts after that
write, so the field needs no lock. The test far end keeps the Call-ID of the
INVITE it received (`InviteSeen.CallID`).

## far_media (contract revision 9, §3.3)

An outbound call's RTP is read from the INVITE on (`startReading` right after
the INVITE goes out, not from early media or the answer), so the session sees
every packet the far end sends. `Session.ReadLoop` notes the first packet's
arrival and counts packets until `Answered`, before the payload-type filter;
`end` puts both on `ended` as `far_media`. `EarlyMediaThenAnswer` (played),
`EarlySDPNoMedia` (183 with SDP, silence, then the answer and a tone) and
`RingThenAnswer` (nothing at all) are the three cases the tests tell apart.

## first_response (contract revision 18, §3.5)

`run` notes the first response to the INVITE (`Call.noteResponse`) from
WaitAnswer's `OnResponse`, which sees every response — 100 included, a 401/407
before sipgo retries with credentials, the final one. A response sipgo reads
itself while cancelling (the ring timeout came before anything) passes no
`OnResponse`, so `run` also notes `sess.InviteResponse` once WaitAnswer returns.
`end` puts it on an outbound call's `ended`, absent when none came.

`100 Trying` is hop-by-hop: it tells the trunk answered the INVITE at all, not
that the far end did. The test far ends: `TryingOnly` sends 100 and then
nothing; `farend.StartSilent` is a bare socket that sends nothing at all (a
sipgo UA sends 100 on its own after 200 ms), and its test shortens sipgo's T1
so Timer B comes in about a second.

## codec (contract revision 13, §3.4)

The call keeps the G.711 last agreed (`Call.agreed`): `provisional` sets it
when early media comes up, `up` at the answer (either direction), and the
events name it — `ringing`/`progress` with early media, `answered`, and
`ended`, where it is absent while nothing was agreed (busy, 488 — the
`NotAcceptable` far end — or an inbound call declined). The session's own
payload type is not enough on its own: an outbound call's starts at the
offer's default before anything is agreed.

## listen (contract revision 3, §2.3; its timestamp revision 11)

`listen(call_id, to)` sends the far end's audio of an **answered** call to
`to` (`host:port`, UDP) as RTP: the G.711 the far end sends (PCMU 0 or PCMA 8,
each packet under its own payload type, whichever the SDP agreed — revision
19), **as it arrives from the trunk, no transcoding**, packet for packet with
phone's own sequence (+1) and one SSRC per call. `Session.ReadLoop` drops
everything else: telephone-event, comfort noise. The timestamp keeps the far
end's media time: it moves by the far end's own step, so a far end that
suppresses silence (no RTP while a ringback is off, its timestamp jumping)
is heard with the gap, not as a continuous tone. Where the step means
nothing — a new SSRC, a step backwards, more than a second ahead of the
arrivals — it moves by the arrival time instead (`Out.step`). A far end that
pauses with its timestamp standing still leaves the clock behind the call
(revision 20): a packet that comes with it over 60 ms behind is held
(`Out.hold`), since a stall's first packet looks the same and what is sent
cannot be taken back. The backlog of a stall wins the lag back within the
40 ms window; when nothing does, it was a pause and the clock moves on by what
is missing. The lag is counted from the call's first packet, not step by step,
so short pauses do not add up. One destination per call: a second `listen` moves the stream
to the new address and the old one gets nothing more; `to: ""` stops it.
Sending stops with the call. Refusals: `unknown_call`, `not_answered`
(before answered, unless early media is up — revision 6), `bad_target` (`to` not a resolvable `host:port`). On
success the result is `{"ok": true}` — including for `to: ""`.

`to` is an address on the box network, like audio_in: it is never published
by the box and needs no environment variable of its own.

## press (contract revision 7, §2.7)

`press(call_id, digits, duration_ms?)` queues keys on an answered call: a
worker per call, started with the media in `up`, plays the presses one after
another and publishes `phone.call.pressed` per key once it is over. A key is
`Session.PressDigit`: while it runs, `WritePayload` drops what audio_in and the
silence fill write, and the key's own packets take the stream's sequence and
timestamp, one frame each — RFC 4733 events (same timestamp for the whole
event, the duration growing, the end sent three times) under the payload type
the SDP agreed, else the key's two tones in the call's G.711.

The SDP offer carries `telephone-event` as 101; the far end's answer (its 18x
too) names the number phone sends with, and an inbound offer's own number is
answered back. `farend.AnswerWithDTMF` (telephone-event as 96) and
`farend.AnswerInband` (none) are far ends that log the keys they take off the
line, the in-band ones by a Goertzel per 20 ms frame: the tests hold the
digits, their order, their method and that no audio comes while a key is down.

## Routes (contract revision 8, §4)

`internal/call/routes.go` reads `SIP_ROUTES` into `Config.Routes` once at
start; `dial` looks a name up there and copies the digits into the call. One
rule for names (1 to 32 of `A-Z a-z 0-9 _ -`) and digits (`0-9 * #`). A
route's call goes to `SIP_TRUNK`; `set_route`, `remove_route` and their
pool `SIP_ROUTE_HOSTS` (revisions 12 to 16) are gone in revision 17, a dial's
own host doing what they did.

The digits never leave: no tool answer or error text quotes them, events
carry `route` (the name), and every `[call …]` log line goes through
`Call.logf`, which puts `[name]` where a routed call's digits appear — an
error from sipgo may quote the Request-URI. `routes_test.go` holds the call
side (Request-URI, events and the log captured); `mcpserver/routes_test.go`
the tools' shapes.

## A dial's own host (contract revision 16, §2.1, §4.3)

`dial` may carry `host`, `port`, `transport`: `directOf` (`internal/call/direct.go`)
checks them — an IP, a port in range (5060 when 0), `udp` only, not with `route`,
`to` of `\+?[0-9*#]+` — and the INVITE goes to `sip:<to>@<host>:<port>` with `to`
as given: no `SIP_NUMBER_PREFIX`, no `SIP_STRIP_PLUS`, no pool. `run` leaves the
trunk's `Username`/`Password` out of `WaitAnswer` for such a call (`Call.direct`),
so sipgo returns the host's 401/407 and the call ends `failed` with it. Events
carry `direct: true` and, on any call, the driver's `label`; `Call.scrub` keeps
`host:port`, the host and `to` off log lines as it keeps a route's digits.
`direct_test.go` dials a trunk on `127.0.0.1` and a supplier on `127.0.0.2` at a
port of its own; `mcpserver/routes_test.go` the tool's shape.

## Environment

| Variable | Default | Meaning |
|---|---|---|
| `SIP_TRUNK` | empty | `host:port` calls go to, unless the `dial` names a host (CONTRACT §4.3); empty = the line only takes calls, `dial` ends `failed` |
| `SIP_LISTEN` | `0.0.0.0:5070` | the one SIP socket: calls are received on it and sent from it; its port goes into Via and Contact |
| `SIP_ADVERTISE_ADDR` | the local address toward the trunk | IP in Contact and SDP; set it by hand behind NAT |
| `SIP_USERNAME`, `SIP_PASSWORD` | empty | answer a 401/407 digest challenge |
| `SIP_DEFAULT_FROM` | empty | caller ID when `dial` gives none; empty leaves it to the trunk |
| `SIP_FROM_ALLOW` | empty | comma-separated caller IDs `dial` accepts; empty accepts any |
| `SIP_STRIP_PLUS`, `SIP_NUMBER_PREFIX` | `false`, empty | E.164 → what the trunk dials |
| `SIP_ROUTES` | empty | `name:digits,...`: `dial`'s `route` puts that route's digits in front instead of `SIP_NUMBER_PREFIX` (CONTRACT §4); unreadable stops phone at start |
| `RTP_PORT_MIN`, `RTP_PORT_MAX` | `42000`, `42199` | one UDP port per call |
| `AUDIO_IN_HOST` | `phone` | host part of the audio_in address the answered event reports |
| `AUDIO_IN_PORT_MIN`, `AUDIO_IN_PORT_MAX` | `43000`, `43199` | one UDP port per call, freed when the call ends |
| `PHONE_MAX_CALLS` | `4` | calls at once, both ways; `dial` past it is `capacity`, an INVITE `503` |
| `INBOUND_ANSWER_TIMEOUT` | `30s` | a ringing inbound call with no `answer`/`hangup` gets `480` |
| `RTP_IDLE_TIMEOUT` | `60s` | an answered inbound call with no inbound RTP this long ends `failed` |
| `SIP_INBOUND_ALLOW` | empty | comma-separated source IPs and CIDRs allowed to INVITE; empty accepts any; unreadable stops phone at start |
| `RING_TIMEOUT_DEFAULT_S`, `RING_TIMEOUT_MAX_S` | `30`, `60` | `ring_timeout_s` when left out, and its ceiling |
| `REDIS_ADDR` | `localhost:6379` | where `phone_events` goes |
| `PORT` | `8080` | MCP (streamable HTTP) and `GET /health` |

## Running it

```bash
bash check.sh
docker compose -f docker-compose.sms-voice.yml up -d --build
```

It runs in the SMS → voice app (`docker-compose.sms-voice.yml`), dials `sipp`
(a callee that answers everything) unless `SIP_TRUNK` points elsewhere, and
publishes only MCP on `127.0.0.1:8098`. That app's own mcp-hub lists its tools
as `phone.dial`, `phone.answer`, `phone.listen`, `phone.press` and
`phone.hangup`; it starts after phone is
healthy, because the hub reads tool lists once at startup. A `traceparent` in
the call's
`_meta` goes through the hub and onto every event of the call.

## Showcase

```bash
cd showcase && docker compose up --build --abort-on-container-exit demo
```

Two lines, `alice` and `bob`, alice's trunk being bob. alice dials through her
route `lab` (`SIP_ROUTES=lab:7001`: bob is called as `7001+15550100`, and all
alice's events carry `route: lab`), bob answers
when `incoming` arrives, a 440 Hz tone goes into alice's `audio_in`, bob's
`listen` sends the call's audio to the demo, which counts the packets; alice
presses `1#` and her `pressed` events must say `rfc4733`; alice hangs up, and
both lines' events are printed.

## Check

```bash
bash check.sh
```
