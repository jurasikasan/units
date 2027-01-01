# sip_phone — contract

A telephone line over SIP. It places and takes calls, carries their audio both ways as RTP and
reports what happened. It decides nothing: not whether to answer, what to say or whether to call
again.

## 1. What it is

An outbound call starts with `dial`, an inbound one with the event `phone.call.incoming`. From
`answered` on they are the same. Whoever drives the phone keeps which `call_id` belongs to what.

## 2. Tools

MCP over streamable HTTP, stateless, on `/mcp`; server name `phone`. Each returns at once; what
follows comes as events. All but `dial` answer `{"ok": true}`. `_meta.traceparent` of `dial` is on
every event of its call.

### 2.1 `dial` → `{"call_id": "call-0b8e41f2"}`

| Argument | Meaning |
|---|---|
| `to` | required. E.164: `+` and 7–15 digits. With `host`: see §4.3 |
| `from` | caller ID, passed on as given; absent: `SIP_DEFAULT_FROM`, else the trunk's own |
| `ring_timeout_s` | how long to let it ring; absent: `RING_TIMEOUT_DEFAULT_S`; cut to `RING_TIMEOUT_MAX_S` |
| `route` | a name from `SIP_ROUTES` (§4). Not with `host` |
| `host` | the IP address the call goes to instead of the trunk (§4.3) |
| `port` | `host`'s SIP port, 1–65535; absent: `5060`. Only with `host` |
| `transport` | `udp`, the only one, and the default. Only with `host` |
| `label` | the driver's name for the call, on all its events: 1–32 of `A-Z a-z 0-9 _ -` |

### 2.2 Audio into the call: `audio_in`

The `host:port` in `answered`, open until the call ends.

- **Takes** RTP, L16 48 kHz mono in network byte order, payload type 96, 20 ms a packet, as
  [`speaking`](../../../abilities/speaking/CONTRACT.md) sends it. Other payload types are dropped.
  It goes out as the call's G.711.
- **One sender at a time**, known by its SSRC. Another is dropped until the one before has been
  quiet for 60 ms, then takes over; the far end sees one stream throughout. Voices are not mixed.
- **Pace is the sender's**: a packet goes on as it comes, with no buffer.
- **The line is held**: after 60 ms with nothing the call carries silence until audio comes again.

### 2.3 `listen(call_id, to)`

Sends the far end's audio as RTP to `to` (`host:port`, UDP), from the answer or from early media
on. One destination per call: another `listen` moves the stream, `to: ""` stops it. It stops with
the call.

- **The G.711 as it came**, packet for packet, marker bit too: payload type 0 (PCMU) or 8 (PCMA),
  each packet under its own. A far end may send the one it did not agree to, or change between
  them: go by the packet, not by `codec`. Everything else (DTMF, comfort noise) is dropped.
- **Sequence and SSRC are the phone's**, one SSRC per call, the sequence without gaps.
- **The timestamp is the far end's media time**, 8 kHz: a silence it does not send is a jump in
  the timestamp. Where its own step means nothing (a new SSRC, a step back, or over a second
  ahead of the clock) the time between arrivals is used, in 20 ms frames. It never goes back, and
  runs while nobody listens.
- **Late by up to 200 ms after a pause.** When packets come over 60 ms behind the call's time,
  they are held, 40 ms as a rule, to tell a pause the far end's timestamp did not say (the
  timestamp moves on by it) from a network stall (the backlog goes on with its own steps). A
  backlog that comes nearly as slowly as speech is taken for a pause.

#### 2.3.1 Early media

What an outbound far end plays before it answers: the media comes up on the first `180` or `183`
with SDP the phone can use, and `listen` is allowed once `ringing` or `progress` says
`early_media: true`. The stream goes on across the answer, same SSRC, sequence and timestamp; a
later SDP that moves the far end's address is followed. Nothing is sent to the far end before the
answer.

### 2.4 `hangup(call_id)`

BYE when answered, CANCEL while an outbound call rings, `603` to a ringing inbound one. `ended`
follows. A call that has ended, or never was, is `ok`, with no event.

CANCEL waits for the far end's first response: where none comes, `ended` follows only when the
INVITE times out, 32 s after the dial. So it is when `ring_timeout_s` runs out, too.

### 2.5 Error codes

Tool errors, the text beginning with the code. After a refused `dial` nothing is dialled.

| Code | When |
|---|---|
| `capacity` | `PHONE_MAX_CALLS` are up, or no RTP port is free. Nothing queues |
| `invalid_number` | `to` is not as §2.1 or §4.3 wants it |
| `bad_destination` | `host` with `route`; a `host` that is no IP address; a wrong `port` or `transport`, or either without `host` |
| `bad_label`, `unknown_route` | `label` out of its alphabet or length; `route` not in `SIP_ROUTES` |
| `from_not_allowed` | `SIP_FROM_ALLOW` is set and the caller ID is not in it |
| `unknown_call` | `listen`, `press`: no such call, or it has ended. `answer`: no such call ever |
| `not_answered` | `listen` before the answer with no early media; `press` before the answer |
| `bad_target` | `to` of `listen` is not `host:port`, or does not resolve |
| `not_ringing` | `answer` of a call that is outbound, answered or ended |
| `bad_digits`, `bad_duration` | outside §2.7 |
| `busy` | 8 presses already wait on the call |

### 2.6 `answer(call_id)`

Picks up a ringing inbound call: `200 OK`, then `answered`.

### 2.7 `press(call_id, digits, duration_ms?)`

Presses keys on an answered call of either direction. `digits`: 1–32 of `0-9 * # A-D`, either
case. `duration_ms`: how long each is held, 40–1000, cut to whole 20 ms frames; absent: `100`.

- As RFC 4733 events when the SDP agreed `telephone-event`, else as the key's two tones in the
  call's G.711.
- While a key is down the call's own audio is dropped, not delayed. After each key, 100 ms of it.
- Presses queue in order. When the call ends those waiting are dropped, and a key cut short is not
  reported.

## 3. Events: `phone_events`

[`contracts/events.md`](../../../contracts/events.md); `ce_source`
`/devices/communications/sip_phone`, `ce_subject` the `call_id`. Times are RFC 3339, UTC.

Every event of a call carries `call_id`; `sip_call_id`, its SIP Call-ID, unless the INVITE never
went out (it ties a call to its [capture](../sip_capture/CONTRACT.md)); `route`, the name, and
`label`, when dialled with them; `direct: true` when dialled to a `host`.

| `ce_type` | When | Fields |
|---|---|---|
| `phone.call.incoming` | an INVITE rings here | `from`, the caller's user part as it came, perhaps `anonymous`; `to`, the number called; `offered_at` |
| `phone.call.ringing` | the far end's first 180/183; some trunks send none | `kind`, `early_media`, `ringing_at`, `codec` (§3.1) |
| `phone.call.progress` | early media came up after a `ringing` without it | `kind`, `early_media`, `progress_at`, `codec` |
| `phone.call.answered` | `200 OK`, the media is up | `answered_at`, `audio_in`, `codec` |
| `phone.call.pressed` | a key is over | `digit`; `method`: `rfc4733` or `inband`; `pressed_at`, when it began; `duration_ms` |
| `phone.call.ended` | the call is over | `reason`, `sip_status`, `duration_ms` since the answer (`0`: never answered), and §3.2–3.5 |

Promised:

- every `call_id` from `dial` and every `incoming` ends with exactly one `ended`, its last event;
- in order: `ringing` or `incoming`, `progress`, `answered`, `pressed` one per key, `ended`;
- `ringing` and `progress` at most once, and never on an inbound call.

An event Redis does not take is lost; the call goes on.

### `ended` reasons

`sip_status` is `0` where none is named.

| `reason` | Means | `sip_status` |
|---|---|---|
| `remote-hangup`, `local-hangup` | answered, then they hung up; or `hangup` did | |
| `cancelled` | `hangup` before an outbound call was answered | |
| `busy` | 486 or 600 | the code |
| `no-answer` | `ring_timeout_s` ran out | |
| `declined` | 603, from the callee, or by `hangup` of an inbound call | 603 |
| `abandoned` | the caller gave up before the answer | |
| `unattended` | inbound, nothing done within `INBOUND_ANSWER_TIMEOUT` | 480 |
| `failed` | anything else: another refusal, no trunk, no response, an answer without usable SDP, no RTP (§6.1) | the code of a refusal |

### 3.1 `ringing` and `progress`

`kind` is `"180"` or `"183"`. `early_media` says the media came up with that response, always
`true` on `progress`. Later provisionals are told by no event.

### 3.2 The far end's Reason

From the `Reason` header (RFC 3326) of the BYE, CANCEL or refusal that ended the call:
`q850_cause` (integer) and `q850_text`; `sip_reason_cause` and `sip_reason_text`. Each is absent
when it was not given. The first value of each protocol counts. It does not change `reason`.

### 3.3 `far_media`

On an outbound `ended`: what the far end really sent, where `early_media` is only what its SDP
promised. `first_rtp_at`: its first RTP packet, absent when none came. `early_packets`: how many
came before the answer, or before the end of a call never answered. Every RTP packet counts,
whatever its type, listened to or not.

### 3.4 `codec`

`"PCMA"` or `"PCMU"`, as agreed in SDP, and what the phone sends. On `ringing` and `progress` with
early media; on `answered`, where it may differ from the early one; on `ended` the last agreed,
absent when none was.

### 3.5 `first_response`

On an outbound `ended`: `{"code", "at"}` of the first SIP response of any kind to the INVITE, a
`100` or a 401 challenge too. Absent when none came. A `100` is the next hop's, not the far end's.

## 4. Numbers and caller ID

To `SIP_TRUNK`, the `+` is dropped if `SIP_STRIP_PLUS`, then a prefix goes in front: the `route`'s
digits, else `SIP_NUMBER_PREFIX`. `from` may be anything; a trunk that refuses it ends the call
`failed`.

### 4.3 A dial's own host

With `host` the INVITE goes to `sip:<to>@<host>:<port>` and nowhere else, with or without a
`SIP_TRUNK`.

- `host` is an IP address, not a name. Media is IPv4 only.
- `to` goes in as given: `0-9 * #`, a `+` in front allowed, at most 64. The trunk's prefix and
  `SIP_STRIP_PLUS` do not touch it.
- The trunk's credentials are not sent: a 401/407 ends the call `failed`.
- Any host is tried. Who may call where is settled by who can reach `dial`.
- Neither `host` nor `to` is on an event or in an error, nor are a route's digits. The log shows
  the address the far end's RTP comes from.

## 5. Limits

`PHONE_MAX_CALLS` counts both directions. An INVITE over it, or with no RTP port free, gets `503`
and no event.

## 6. On the wire

SIP and RTP over UDP. The offer is PCMA, PCMU and `telephone-event/8000` (type 101, events 0–16),
20 ms; no `100rel`, so no PRACK. Keys go under the type the far end answers with. Audio is sent to
the SDP's address until the first RTP packet comes, then to where that came from.

### 6.1 Inbound SIP

| Request | Answer |
|---|---|
| INVITE | `100`, `180`, `incoming`; no early media |
| … not from `SIP_INBOUND_ALLOW` | `403`, no event |
| … without readable SDP; with no G.711 | `400`; `488`, no event |
| CANCEL before the answer | `487`, `ended{abandoned}` |
| BYE | `200`, `ended{remote-hangup}`; `481` of an unknown call |
| re-INVITE in an inbound call | `200`; the codec stays, the far end's RTP address may move. `480` while it rings |
| OPTIONS, UPDATE | `200`, OPTIONS with `Allow` |

The answer takes one codec, the first G.711 in the offer's order, and `telephone-event` under the
offer's own type. One To-tag per call, Contact on `180` and `200`, CRLF in SDP. When an
offer's address is `0.0.0.0` or a name, audio first goes to the address in its Via.

An answered inbound call with no RTP for `RTP_IDLE_TIMEOUT` is hung up, `ended{failed}`. An outbound
one is not watched, and a re-INVITE in it is not followed: it is taken for a new call.

## 7. Config

| Variable | Meaning | Default |
|---|---|---|
| `REDIS_ADDR` | where `phone_events` is | `localhost:6379` |
| `PORT` | MCP and `GET /health` (`{"status":"ok"}`) | `8080` |
| `SIP_TRUNK` | `host:port` calls go to; empty: a `dial` without `host` ends `failed` | empty |
| `SIP_USERNAME`, `SIP_PASSWORD` | the trunk's digest | empty |
| `SIP_LISTEN` | the SIP socket, both ways, published | `0.0.0.0:5070` |
| `SIP_ADVERTISE_ADDR` | our IP in Contact and SDP; set it behind NAT | the local address toward the trunk |
| `SIP_DEFAULT_FROM` | caller ID when `dial` gives none | empty |
| `SIP_FROM_ALLOW` | caller IDs allowed, by comma, no spaces; empty: any | empty |
| `SIP_STRIP_PLUS`, `SIP_NUMBER_PREFIX` | §4; `true` strips | empty |
| `SIP_ROUTES` | `name:digits,…`: names as `label`, digits of `0-9 * #` | empty |
| `SIP_INBOUND_ALLOW` | IPs and CIDRs that may call in, by comma; empty: any | empty |
| `INBOUND_ANSWER_TIMEOUT` | ringing without `answer` or `hangup` | `30s` |
| `RTP_IDLE_TIMEOUT` | §6.1 | `60s` |
| `RING_TIMEOUT_DEFAULT_S`, `RING_TIMEOUT_MAX_S` | §2.1 | `30`, `60` |
| `PHONE_MAX_CALLS` | calls at once | `4` |
| `RTP_PORT_MIN`, `RTP_PORT_MAX` | a port a call, published | `42000`, `42199` |
| `AUDIO_IN_HOST` | the name senders reach `audio_in` by | `phone` |
| `AUDIO_IN_PORT_MIN`, `AUDIO_IN_PORT_MAX` | a port a call, for the internal network only | `43000`, `43199` |

A `SIP_ROUTES` or `SIP_INBOUND_ALLOW` it cannot read stops the phone at start.
