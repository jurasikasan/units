# sip_phone — contract (C1)

Revision 20. Revision 2 took the mouth out of the line (speaking is a unit of its own,
`abilities/speaking`); 3 added the call's audio out, for a listener such as
[`senses/hearing`](../../../senses/hearing/CONTRACT.md) (`listen`, §2.3); 4 added inbound
calls (`incoming`, `answer`, §2.6, §6.1); 5 has the line hold silence while `audio_in` is
quiet (§2.2); 6 hears the far end before the answer — early media from a 180/183 with SDP
(§2.3.1) — says what `ringing` was and adds `progress` (§3), and carries the far end's
`Reason` header on `ended` (§3.2). Everything 6 adds is new fields, one new event and
`listen` allowed earlier: a driver of revision 5 sees no difference. 7 adds `press`
(§2.7), DTMF into an answered call, and its event `pressed` (§3); for it phone offers
`telephone-event` in its SDP (§6). A driver of revision 6 sees no difference. 8 lets
`dial` name a route (§2.1, §4): the trunk prefix per call, `to` staying E.164; the
route's name is on the call's events (§3). A driver of revision 7 sees no difference. 9
puts `far_media` on an outbound call's `ended` (§3.3): what the far end really sent, not
what its SDP promised. A new field: a driver of revision 8 sees no difference. 10 puts
`sip_call_id` on every event (§3), how a call's capture is found. A new field again. 11
says what `listen`'s timestamp means (§2.3): the far end's media time, so a far end's
silence — no RTP, its timestamp jumping — stays a gap in what `listen` sends, where 10
closed it up. A driver sees no difference; a listener that places sound by timestamp
hears the gaps. 12 lets a driver set routes while phone runs (`set_route`, `remove_route`,
§2.8, §4.1), by name and digits under the rules of `SIP_ROUTES`, which it cannot touch; a
route name is at most 32 characters, in `SIP_ROUTES` too. A driver of revision 11 sees no
difference. 13 names the G.711 agreed with the far end, `codec`, on `ringing`/`progress`,
`answered` and `ended` (§3.4), so a quality verdict says what it was measured on. A new
field: a driver of revision 12 sees no difference. 14 lets a driver's route name the host its
calls go to (`set_route`'s `host`, §2.8, §4.2), within a pool the deployment sets
(`SIP_ROUTE_HOSTS`), and has `SIP_INBOUND_ALLOW` take CIDRs (§6.1). A new optional argument
and a new error: a driver of revision 13 sees no difference. 15 lets a new sender take a
call's `audio_in` once the one before it has gone quiet (§2.2, "One sender"), where 14 kept
the first SSRC for the life of the call. Still one sender at a time; a driver of revision 14
that speaks through one stream sees no difference. 16 lets `dial` name the call's destination
itself — `host`, `port`, `transport` (§2.1, §4.3) — so a call needs no route set beforehand:
`to` goes into the Request-URI as given, the trunk's prefix and credentials do not, and
there is no pool. Any call may carry a `label`, on its events, and a call dialled to a host
carries `direct: true` (§3). New optional arguments, new fields, two new errors: a driver
of revision 15 sees no difference. 17 takes out what 16 made needless: `set_route` and
`remove_route` (12, 14) are gone, and with them a route's `host`, the pool
`SIP_ROUTE_HOSTS` and the errors `bad_route`, `fixed_route`, `host_not_allowed`. A call
that goes elsewhere than `SIP_TRUNK` names its host in `dial` (§4.3); routes are
`SIP_ROUTES`' only (§4), digits in front of the number, to `SIP_TRUNK`. A driver of
revision 16 that called either tool gets MCP's error for an unknown tool, and a `dial`
naming a route it would have set is `unknown_route`, nothing dialled; one that did not
sees no difference. 18 puts `first_response` on an outbound call's `ended` (§3.5): the
code and time of the first SIP response of any kind to its INVITE, absent when none came —
whether the trunk answered the INVITE at all. A new field: a driver of revision 17 sees no
difference. 19 mirrors either G.711 to `listen`, each packet under its own payload type
(§2.3), where 18 dropped every packet that was not of the codec agreed: a far end that
answers PCMA and sends PCMU is heard. A driver sees no difference; a listener has to go by
each packet's payload type, as it had to across the answer. 20 keeps `listen`'s timestamp
on the call's time across a pause the far end's timestamp does not say (§2.3), where 19 fell
behind by every such pause; what comes after one is sent up to 40 ms late, 200 at most. A
driver sees no difference.

## 1. What it is

A device: a telephone line. It places calls, carries audio into them and reports what
happened.
It executes and reports; it never decides. Whoever drives it — a script, a
dialogue engine, an LLM — calls its tools and reads its events.

- **Tools** over MCP, through mcp-hub under the server name `phone`: `dial`, `answer`,
  `listen`, `press`, `hangup` for calls. Each returns at once; what follows comes as events.
- **Audio into a call** is RTP sent to the call's `audio_in` address, which comes with
  `answered` (§2.2). Who sends it — the speech apparatus, a recorder, another line — is
  not phone's business.
- **Audio out of a call** — what the far end says, or plays before it answers — is RTP
  phone sends to the address given to `listen` (§2.3).
- **Events** on the Redis stream `phone_events`, in the envelope of
  [`contracts/events.md`](../../../contracts/events.md).
  `ce_source` is `/devices/communications/sip_phone`, `ce_subject` is the `call_id`.

Calls go both ways. An outbound call starts with `dial`. An inbound call starts as an
event nobody asked for, `phone.call.incoming`; phone rings it and waits for a driver to
`answer` or `hangup`. From `answered` on, both are the same call: `audio_in`, `listen`,
`hangup`, `ended`.

### What it does not do

- does not create chats or situations and does not know which one a call belongs to —
  a consumer keeps `call_id` → its own context;
- does not speak: no TTS, no voices, no texts. It carries into the call whatever
  arrives at `audio_in`, narrowed to what the call carries (G.711 at 8 kHz);
- does not greet, fill pauses with words or sounds, or retry a call. Silence on the
  wire is another matter: keeping the RTP going is the line's (§2.2);
- does not decide whether to take a call, when to pick up, or who answers: it reports
  `incoming` and rings until told. How long to let it ring before answering (a random
  hold, say) is the driver's;
- does not hear: it carries the far end's audio to whoever `listen` names. Echo
  suppression and what counts as speech are the hearing apparatus's; whether anyone
  listens at all is the driver's choice, not a flag here.

## 2. Tools

Errors are MCP tool errors (`isError: true`) whose text starts with a code from §2.5.
The examples show `arguments` and `structuredContent`.

### 2.1 `dial(to, from?, ring_timeout_s?, route?, host?, port?, transport?, label?)` → `call_id`

Starts a call and returns before anyone answers.

| Argument | Required | Meaning |
|---|---|---|
| `to` | yes | E.164: `+` and digits (§4). With `host`: the Request-URI's user as given, `0-9 * #` with an optional `+` in front, at most 64 (§4.3) |
| `from` | no | caller ID as the caller wants it, passed on as given (§4); empty = the trunk's own |
| `ring_timeout_s` | no | how long to let it ring; default and ceiling from env |
| `route` | no | a route phone knows by name, from `SIP_ROUTES` (§4): its digits go in front of the number instead of the default prefix, the call to `SIP_TRUNK`. Not with `host` |
| `host` | no | the IP address (IPv4 or IPv6, no name) the call goes to instead of the trunk or a route (§4.3) |
| `port` | no | `host`'s SIP port, 1–65535; default 5060. Only with `host` |
| `transport` | no | `udp`, the only one in this revision; default `udp`. Only with `host` |
| `label` | no | a name the driver gives the call — a leg: `tested`, `alt` — on every event of the call (§3); 1 to 32 of `A-Z a-z 0-9 _ -`. Any call |

```json
{"to": "+380441234567", "from": "+380501112233", "ring_timeout_s": 30, "route": "alt1"}
```
```json
{"call_id": "call-0b8e41f2"}
```

Over the call limit `dial` fails at once with `capacity`; it does not queue (§5). A
`route` phone does not know fails with `unknown_route` and nothing is dialled — never
the number without the route's digits.

```json
{"to": "3456#64211234567", "from": "35988765432", "host": "203.0.113.10", "port": 5060,
 "transport": "udp", "label": "tested"}
```

A dial with `host` goes there: INVITE to `sip:3456#64211234567@203.0.113.10:5060`. `host`
together with `route`, a `host` that is not an IP address, a `port` out of range, a
`transport` other than `udp`, and `port` or `transport` without `host` fail at once with
`bad_destination`, its text naming what is wrong; nothing is dialled.

### 2.2 Audio into the call

Once a call is answered, phone takes RTP for it at `audio_in` — a `host:port` it names
in `phone.call.answered` (§3) — and forwards it into the call.

- **What it accepts:** L16, 48 kHz, mono, payload type 96, 20 ms packets — what
  [`speech`](../speech/CONTRACT.md) §4 sends. phone resamples to 8 kHz and encodes the
  call's G.711. Opus (payload type 111) when speech sends it.
- **One sender:** one SSRC at a time owns the call's `audio_in`, the first to arrive to
  begin with. While the owner is live, packets with another SSRC are dropped; once it has
  been quiet for 60 ms — the moment phone starts holding the line, below — the next SSRC
  to arrive takes over, and phone logs the change (old SSRC → new). Two live streams are
  never mixed. A sender may so close its stream and open another, or hand the call to
  someone else, between utterances. The far end sees no change: what goes down the leg
  keeps the call's own SSRC, sequence and timestamp, and the silence bridges the gap
  (RFC 3550 §8; RFC 7667's source change).
- **Pace is the sender's:** phone forwards packets as they come, with no queue beyond a
  small jitter buffer.
- **phone holds the line:** while nothing arrives at `audio_in` for 60 ms (three
  frames), the call carries G.711 silence, one packet per 20 ms, on the same stream
  (sequence and timestamp continuing), until audio arrives again — from `answered` on.
  A trunk drops a call whose RTP stops for a few seconds, and a sender between two
  utterances, or with nothing to say yet, is not the one to know that.
- `audio_in` closes with the call. It is meant for the box's internal network, not for
  the world: its port range is not published (§6).

### 2.3 `listen(call_id, to)`

Starts sending the far end's audio of a call as RTP to `to` (`host:port`, UDP) — e.g. a
hearing session's `audio_in`. The call must have media: answered, or early media up
(§2.3.1).

- **What it sends:** the G.711 the far end sends, as it arrives from the trunk, packet for
  packet, with phone's own sequence, timestamp and one SSRC per call; the far end's marker
  bit goes on as it came. No transcoding, no widening of the band.
- **Payload types:** 0 (PCMU) and 8 (PCMA), each packet under its own, whichever of the two
  the SDP agreed (`codec`, §3.4) and on calls of either direction. A far end may answer with
  one and send the other, or change between them mid-call with no SDP: all of it is sent
  on, one stream. Nothing else reaches `to`: `telephone-event`, comfort noise and any other
  payload type are dropped. What phone sends to the far end is the agreed codec always.
- **The timestamp is the far end's media time** (8 kHz). Between two packets it advances
  by the far end's own timestamp step: a far end that sends nothing through a silence,
  its timestamp jumping by it, is sent on with the same jump — the sequence stays
  contiguous. Where that step means nothing — a new far-end stream or SSRC (early media,
  then the answer; a re-INVITE), a step backwards, or one more than a second ahead of
  the time that passed — it advances by the time that passed between the packets'
  arrivals, in whole 20 ms frames, never backwards. It runs while nothing is listening,
  so a `listen` that starts or moves later carries on in the far end's time.
- **A pause the timestamp does not say.** Some far ends send nothing through a pause and
  leave their timestamp standing: the next packet is one frame on, seconds later. The
  timestamp sent to `to` does not fall behind the call by it. When a packet comes with it
  more than 60 ms behind the time passed since the call's first packet, phone holds that
  packet and those after it until it is clear why, for 40 ms as a rule:
  - nothing more comes, or comes at the pace of speech: a pause. The timestamp moves on by
    what is missing, before the first held packet, so the sound is placed when it came.
  - packets come faster than they play: a network stall, and this is its backlog. They are
    sent on with the far end's own steps, once they have caught up or after 200 ms at most,
    and the timestamp is at the call's time after them.

  A backlog that comes nearly as slowly as speech (a packet every 14 ms or more) is taken
  for a pause; the timestamp is then ahead of the call until the far end's next pause. A far
  end whose timestamp says its pauses is not held.
- **One destination per call:** a second `listen` moves the stream to the new `to`;
  `to: ""` stops it.
- Sending stops with the call.

```json
{"call_id": "call-0b8e41f2", "to": "hearing:44017"}
```
```json
{"ok": true}
```

Errors: `unknown_call`, `not_answered` (before `answered`, unless early media is up),
`bad_target` (`to` is not `host:port` or does not resolve).

#### 2.3.1 Early media

An outbound call's far end may play audio before it answers — ringback of its own, an
operator's announcement, a recorded message — in a `183 Session Progress` (or `180`)
that carries SDP. phone brings the media up on the first such response:

- **When:** a 180 or 183 with an SDP answer phone can use (one of the G.711 it offered).
  A provisional without SDP brings nothing up; neither does one whose SDP phone cannot
  use. `ringing` (or `progress`, §3) says `early_media: true` once media is up, and goes
  out after it is up: a driver reacting to the event may `listen` at once.
- **`listen`** is allowed from then on. Before it (a plain `180`, or nothing yet) it is
  still `not_answered`.
- **One stream across the answer:** what was set with `listen` goes on through the
  `200 OK` to the same `to`, with the same SSRC, sequence and timestamp continuing — no
  gap and no second `listen`. A later 18x with SDP, or the 200 OK's SDP, that moves the
  far end's RTP address or changes the codec is followed. The packets sent to `to` carry the
  payload type the far end sent them in (PCMA early, PCMU answered is possible).
- **Nothing is sent to the far end** before `answered`: `audio_in` and the silence that
  holds the line (§2.2) begin with the answer, as before.
- **Before and after the answer** are told apart by the events, not by the stream:
  `answered_at` is the moment of the 200 OK. What a tone before it or after it means (free
  ringback, charged fake ringback) is the consumer's to judge.
- Inbound calls have no early media (§6.1).

### 2.4 `hangup(call_id)`

Ends the call: BYE if answered, CANCEL if still ringing (early media or not); `audio_in`
closes. The `ended`
event follows (§3).

```json
{"call_id": "call-0b8e41f2"}
```
```json
{"ok": true}
```

Hanging up a call that already ended is not an error: `{"ok": true}`, no second `ended`.

On a ringing inbound call `hangup` declines it with `603 Decline`; `ended{declined}`
follows.

### 2.5 Error codes

| Code | When |
|---|---|
| `capacity` | the call limit is reached (§5) |
| `invalid_number` | `to` is not E.164; with `host`, not `0-9 * #` with an optional `+` in front, or longer than 64 (the error does not quote it) |
| `bad_destination` | `dial` with `host` and `route`, a `host` that is not an IP address, a `port` outside 1–65535, a `transport` other than `udp`, or `port`/`transport` without `host` (§4.3) |
| `bad_label` | `dial` with a `label` outside 1 to 32 of `A-Z a-z 0-9 _ -` |
| `from_not_allowed` | an allowlist is configured and `from` is not on it (§4) |
| `unknown_call` | no such call (`hangup`, `listen`, `press` of an id phone never gave) |
| `not_answered` | `listen` before the call is answered, with no early media up (§2.3.1); `press` before the answer, early media or not |
| `bad_target` | `listen` with a `to` that is not `host:port` or does not resolve |
| `unknown_route` | `dial` with a `route` not in `SIP_ROUTES` (§4) |
| `not_ringing` | `answer` of a call that is outbound, already answered or ended |
| `bad_digits` | `press` with no digits, more than 32, or a key outside `0-9 * # A-D` |
| `bad_duration` | `press` with `duration_ms` outside 40–1000 |
| `busy` | `press` while 8 presses already wait on the call |

### 2.6 `answer(call_id)`

Picks up a ringing inbound call: `200 OK` with the SDP answer (§6.1). `answered` follows
with `audio_in`, as for an outbound call.

```json
{"call_id": "call-in-6c0e93d1"}
```
```json
{"ok": true}
```

Errors: `unknown_call`; `not_ringing`.

### 2.7 `press(call_id, digits, duration_ms?)`

Presses keys on an answered call, as a person on a phone would: an IVR's menu, a PIN.
Returns at once; each digit, once it is over, comes as `phone.call.pressed` (§3), so a
press sits on the call's timeline beside what was heard.

| Argument | Required | Meaning |
|---|---|---|
| `call_id` | yes | an answered call, either direction |
| `digits` | yes | the keys in order, 1 to 32 of `0-9 * # A-D` (`a-d` are the same keys) |
| `duration_ms` | no | how long each key is held, 40–1000, in whole 20 ms frames; `100` if left out |

```json
{"call_id": "call-0b8e41f2", "digits": "1#", "duration_ms": 120}
```
```json
{"ok": true}
```

- **How it goes down the line.** When the call's SDP agreed `telephone-event` (§6), as
  RFC 4733 events under the payload type the far end named: a packet every 20 ms on the
  call's own stream (its SSRC, sequence and timestamp), the first with the marker bit,
  volume 10 (−10 dBm0), the end sent three times. When it did not, in-band: the key's two
  tones (ITU-T Q.23), about −7 dBm0 each, in the call's G.711. `pressed` says which.
- **The call's audio** — what arrives at `audio_in`, or the silence that holds the line
  (§2.2) — is held back while a key is down: it is dropped, not delayed. Between keys,
  and after the last, 100 ms of the call's own audio.
- **Order.** Presses on one call queue and go one after another, in the order given; at
  most 8 wait. When the call ends, what waits is dropped, and a key cut short is not
  reported.
- Not before the answer: early media is the far end playing, not a line to press on.

Errors: `unknown_call`; `not_answered`; `bad_digits`; `bad_duration`; `busy`.

### 2.8 `set_route` and `remove_route`

Gone in revision 17: a call names its host in `dial` (§4.3). Revisions 12 to 16 had them.

## 3. Events

Stream `phone_events`. `data` is JSON; every event carries `call_id`, and `sip_call_id`,
the SIP Call-ID of the call's dialog, from the first event that has a dialog: an
outbound call's from the INVITE on (`ringing` onwards; an `ended` of a dial whose INVITE
never went out has none), an inbound call's from `incoming`. It is what ties a call to
anything kept by Call-ID outside phone, such as its capture (UNIT-183). Every event of a
call dialled with a `route` — from `SIP_ROUTES` or set at runtime — also carries `route`, the
route's name (never its digits). Every event of a call dialled with a `label` carries
`label`, and of a call dialled to a `host` carries `direct: true` — never the host, the port
or `to` (§4.3).

| `ce_type` | When | `data` beyond `call_id` |
|---|---|---|
| `phone.call.incoming` | an INVITE arrived and is ringing (`100`, `180` sent) | `from`, `to`, `offered_at` |
| `phone.call.ringing` | the far end's first 180/183. Not guaranteed — some trunks send nothing until the answer | `kind`, `early_media`, `ringing_at` (§3.1); `codec` when early media is up (§3.4) |
| `phone.call.progress` | early media came up on a later 180/183, after a `ringing` that had none (§3.1) | `kind`, `early_media`, `progress_at`, `codec` (§3.4) |
| `phone.call.answered` | 200 OK, media up | `answered_at`, `audio_in`, `codec` (§3.4) |
| `phone.call.pressed` | a key of a `press` went down the line and is over (§2.7) | `digit`, `method` (`rfc4733` or `inband`), `pressed_at` (when it began), `duration_ms` |
| `phone.call.ended` | the call is over, for any reason | `reason`, `sip_status`, `duration_ms`; the far end's Reason when it gave one (§3.2); `far_media` on an outbound call (§3.3); `codec` when one was agreed (§3.4); `first_response` on an outbound call that got any response (§3.5) |

Guarantees a consumer may build on:

- every `dial` that returned a `call_id` ends with exactly one `phone.call.ended`, and it
  is the call's last event;
- `ringing` before `progress` before `answered` before `ended`, when they occur;
- `pressed` only between `answered` and `ended`, one per key, in the order pressed;
- `ringing` at most once per call, `progress` at most once, and `progress` only after a
  `ringing` with `early_media: false`;
- every `incoming` ends with exactly one `phone.call.ended`, its last event; `incoming`
  before `answered` before `ended`. An inbound call never has `ringing` or `progress`
  (those are the far end ringing for us).

In `incoming`:

- `from` — the caller's number as the INVITE's From user part carried it; may be
  `anonymous` or not a number at all. phone passes it on, does not judge it.
- `to` — the number called (the Request-URI user part): which of our numbers rang.

```json
{"call_id": "call-in-6c0e93d1", "from": "+380501112233", "to": "380441234567", "offered_at": "2026-11-01T15:02:11.410Z"}
```

```json
{"call_id": "call-0b8e41f2", "answered_at": "2026-10-29T10:15:03.104Z", "audio_in": "phone:43012", "codec": "PCMA"}
```

### 3.1 `ringing` and `progress`

`ringing` is the far end's first `180 Ringing` or `183 Session Progress`; later
provisionals do not repeat it.

- `kind` — `"180"` or `"183"`: which one it was.
- `early_media` — `true` when that response carried SDP phone took, so the far end's audio
  is flowing and `listen` is allowed (§2.3.1); `false` otherwise.
- `ringing_at` — when phone received it, RFC 3339 UTC in the format of `answered_at`.

`progress` reports early media that comes up later: the first 180/183 with usable SDP
after a `ringing` whose `early_media` was `false`. Its `kind` is that response's,
`early_media` is always `true` (the field is there so one decoder reads both events), and
`progress_at` is when it arrived. A call whose first provisional already had SDP never has
`progress`; a further SDP that only moves the media is followed (§2.3.1) and reported by
nothing.

```json
{"call_id": "call-0b8e41f2", "kind": "183", "early_media": true, "ringing_at": "2026-10-29T10:15:01.230Z", "codec": "PCMA"}
```

What the callee heard is not phone's to report in this revision: speech reports what it
sent (`heard` in `speechsynth.speak-complete`). If a driver ever needs the wire's truth, it is a phone
event to add then.

### `ended` reasons

A closed list:

| `reason` | Means | `sip_status` |
|---|---|---|
| `remote-hangup` | answered, then the callee hung up | — |
| `local-hangup` | answered, then we did (`hangup`) | — |
| `cancelled` | we hung up while it was still ringing | — |
| `busy` | 486 / 600 | the code |
| `no-answer` | rang until `ring_timeout_s`; we sent CANCEL | — |
| `declined` | outbound: the callee sent 603; inbound: we declined with `hangup` | 603 |
| `abandoned` | inbound: the caller gave up (CANCEL) before we answered | — |
| `unattended` | inbound: nobody answered or declined within `INBOUND_ANSWER_TIMEOUT`; phone sent `480` | 480 |
| `failed` | anything else: no route, 404/484, the trunk refused the caller ID, a network error | the code, or 0 if no response came |

```json
{"call_id": "call-0b8e41f2", "reason": "remote-hangup", "sip_status": 0, "duration_ms": 14820,
 "q850_cause": 16, "q850_text": "Normal call clearing"}
```

What a reason means for an errand (delivered, interrupted, unanswered) is decided by the
consumer, not here.

### 3.2 The far end's Reason

When the message from the far end that ended the call — its BYE, its CANCEL of an inbound
call, or its final non-2xx response to our INVITE — carries a `Reason` header (RFC 3326),
`ended` carries what it said, per protocol:

| Field | From | Type |
|---|---|---|
| `q850_cause` | `Reason: Q.850;cause=…` — the ISDN/SS7 cause a carrier maps through | integer, 1–127 |
| `q850_text` | its `text=`, unquoted | string |
| `sip_reason_cause` | `Reason: SIP;cause=…` | integer (a SIP status code) |
| `sip_reason_text` | its `text=`, unquoted | string |

- **Absent, not zero:** a protocol the far end did not give has no fields at all; a value
  with no `text=` has no `…_text`. An `ended` without a far-end Reason looks as in
  revision 5.
- Several values (in one header, comma-separated, or in several headers): the first per
  protocol counts. Other protocols, and values without a numeric `cause`, are ignored.
- Only the far end's: our own BYE or CANCEL (`local-hangup`, `cancelled`, `no-answer`)
  carries none, and phone does not report what it would have said.
- phone passes the cause on; it does not map it onto `reason`. A `remote-hangup` with
  `q850_cause: 16` and one with `q850_cause: 31` are the same `reason` here; what the
  cause means is the consumer's.

### 3.3 What the far end sent: `far_media`

`early_media` on `ringing`/`progress` says a 180/183 carried SDP phone could take: a
promise. `far_media` on an outbound call's `ended` says what came:

- `first_rtp_at` — when phone received the far end's first RTP packet of the call;
  absent when none came.
- `early_packets` — how many of the far end's RTP packets arrived before the answer, or
  before the end of a call never answered; `0` when none did.

Every packet on the call's RTP port counts, whatever its payload type (audio, DTMF,
comfort noise), from the INVITE on, whether or not anyone `listen`s. So early media that
played has `early_packets` above zero and `first_rtp_at` before `answered_at`; a 183 with
SDP and no audio has `early_media: true` and `early_packets: 0`; an answer that brought no
audio at all has no `first_rtp_at`. A refused call has `far_media` too. Inbound calls
have none.

```json
{"call_id": "call-0b8e41f2", "reason": "remote-hangup", "sip_status": 0, "duration_ms": 4002,
 "far_media": {"first_rtp_at": "2026-10-29T10:15:01.251Z", "early_packets": 340}}
```

### 3.4 `codec`

Which G.711 phone and the far end agreed in SDP: `"PCMA"` or `"PCMU"`. It is what phone
sends, and what a far end that keeps to its answer sends; one that does not is still heard,
and the payload type of what `listen` sends says so (§2.3).

- On `ringing` or `progress` when early media is up (`early_media: true`): what that
  provisional's SDP agreed. A `ringing` without early media has none.
- On `answered`: what the answer agreed — the far end's 200 OK on an outbound call,
  phone's own 200 OK on an inbound one. It may differ from the early media's (PCMA early,
  PCMU answered is possible, §2.3.1).
- On `ended`: the last one agreed, early or at the answer; absent when none was — a call
  refused before any SDP (busy, 488), an inbound call declined or never answered.
- A later SDP that changes the codec (a further 18x, a re-INVITE) is reported by nothing
  until `ended`. `far_media` (§3.3) is what the far end really sent; `codec` is what was
  agreed.

### 3.5 `first_response`

`first_response` on an outbound call's `ended` is the first SIP response of any kind
phone received to the call's INVITE — `100 Trying`, a 18x, the 2xx, a 4xx–6xx, a 401/407
challenge:

- `code` — its status code, integer.
- `at` — when phone received it, RFC 3339 UTC in the format of `answered_at`.

It is absent when nothing came back: the INVITE timed out (Timer B) or never left (a
transport error). Inbound calls have none. Later responses, and the one that ended the
call, are on `sip_status` and the other events, not here.

What it tells, and what not: `100 Trying` is hop-by-hop. It comes from the next hop — the
trunk, an SBC — not from the far end, and says the trunk answered the INVITE at all, not
that the far end did. So `first_response.code: 100` with no `ringing` is "the trunk took
the call and nothing more came", and no `first_response` is "nothing came back", which
an `ended` of `reason: no-answer` or `failed` with `sip_status: 0` does not tell apart
on its own.

```json
{"call_id": "call-0b8e41f2", "reason": "no-answer", "sip_status": 0, "duration_ms": 0,
 "far_media": {"early_packets": 0}, "first_response": {"code": 100, "at": "2026-10-29T10:15:00.412Z"}}
```

## 4. Numbers and caller ID

- `to` is E.164. Turning it into what the trunk wants (no `+`, a prefix) is phone's job,
  from env: `SIP_STRIP_PLUS` drops the `+`, then a prefix goes in front.
- The prefix is `SIP_NUMBER_PREFIX`, or, when `dial` names a `route`, that route's digits
  instead. Routes come from `SIP_ROUTES` — comma-separated `name:digits`, a name of 1 to 32
  of `A-Z a-z 0-9 _ -`, digits of `0-9 * #`, e.g. `tested:7001#,alt1:7002`. The digits of `SIP_ROUTES` are the
  deployment's and stay in its env; drivers dial routes by name only. `#` and `*` go into
  the Request-URI as they are. A `SIP_ROUTES` phone cannot read stops it at start.
- A route goes to `SIP_TRUNK`: routes are digits only. A call to elsewhere names its host in
  `dial` (§4.3).
- `from` is passed on as given — it may come from an incoming SMS, so it can be anything
  the sender used. phone does not judge it; if the trunk refuses it, the call ends
  `failed` with the trunk's code. An optional allowlist in env limits it; with no
  allowlist, phone tries whatever it is given. Access to `dial` is the control.

### 4.1 Routes set at runtime, 4.2 A route's host

Gone in revision 17 with `set_route` (§2.8), and the pool `SIP_ROUTE_HOSTS` with them: phone
reads that variable no more. §4.3 is how a call goes to a host of its own.

### 4.3 A dial's own host

- `dial` may name where its call goes (§2.1): `host`, `port` (5060 if left out), `transport`
  (`udp`, the only one in this revision; TCP and TLS later). The INVITE goes to
  `sip:<to>@<host>:<port>`, nowhere else. Without `host` a call goes as before: its `route`,
  else `SIP_TRUNK`.
- `to` goes into the Request-URI as given: the caller builds the supplier's tech prefix,
  separator and number format, `+` included if the supplier wants it. `SIP_NUMBER_PREFIX`,
  `SIP_STRIP_PLUS` and routes are the trunk's and do not touch it.
- `host` is an IP address, no name: phone resolves nothing. An IPv4 address written as IPv6
  (`::ffff:a.b.c.d`) is the IPv4 one.
- **No pool.** phone is a device: it tries the call it is told to make. Who may tell it, and
  where to, is decided before `dial` — by the driver's access to phone — not by phone.
  Test accesses to a supplier are the owner's to keep short-lived and to close.
- **No trunk credentials.** `SIP_USERNAME`/`SIP_PASSWORD` belong to `SIP_TRUNK` and go to no
  other host: a 401/407 from `dial`'s host ends the call `failed` with that code. A
  supplier's own digest is not in this revision. With `SIP_TRUNK` empty a call with `host`
  still goes.
- `from` as for any call (§4): passed on as given, the default and the allowlist apply.
- In-dialog requests (ACK, BYE, re-INVITE) go where the dialog learnt, as for any call.
- Neither the host nor `to` is on an event, an error or a log line: events carry
  `direct: true` and the driver's `label`; a log line shows `[host]` and `[to]` in their
  place.

## 5. Limits

- At most `N` calls at once (env). Over it, `dial` fails with `capacity` straight away;
  whether to wait and try again is the caller's call.
- `ring_timeout_s`: a default and a ceiling, both from env.
- One sender at a time per call's `audio_in` (§2.2).
- Inbound counts against the same limit as outbound. An INVITE over it gets `503` at
  once and no events: a call never offered to a driver is not a call.

## 6. On the wire

**SIP 5070/udp, RTP 42000–42199/udp**. G.711 only; PCMA or PCMU in the
far end's order of preference. Beside it phone offers `telephone-event/8000` (RFC 4733,
payload type 101, events 0–16) and sends `press` with the number the far end answers
with; an answer without it means in-band keys (§2.7).

Outbound, early media (§2.3.1) is taken from an unreliable 180/183: phone does not offer
`100rel`, so it sends no PRACK.

`audio_in`: **43000–43199/udp**, one port per call, on the internal network only — not
published. `AUDIO_IN_HOST` is the name senders reach phone by (default `phone`).

### 6.1 Inbound SIP on the wire

On the same SIP port and RTP range as outbound, as a carrier SBC expects.

- **INVITE** → `100 Trying`, `180 Ringing`, `incoming`. No early media: nothing is sent
  before `200 OK`.
- **Codec:** one G.711 flavour in the answer, the first of PCMA/PCMU in the offer's own
  order of preference. An offer with neither gets `488`, no events. A `telephone-event`
  in the offer is answered under the caller's own payload type.
- **re-INVITE** keeps the socket and codec and may move the far end's RTP address.
  **OPTIONS** → `200` with `Allow`; **UPDATE** → `200`. **CANCEL** before the answer →
  `487` to the INVITE, `ended{abandoned}`; **BYE** → `ended{remote-hangup}`.
- One To-tag per call on both `180` and `200`; Contact on every dialog-establishing
  response; SDP lines end in CRLF.
- **RTP:** symmetric latching (RFC 4961) — audio goes where packets come from. Non-audio
  payload types (RFC 4733 DTMF the far end sends, comfort noise) are dropped, not passed
  to `listen`. No
  inbound RTP for `RTP_IDLE_TIMEOUT` on an answered call → BYE, `ended{failed}`.
- Who may call in: `SIP_INBOUND_ALLOW` — a comma list of source IPs and CIDRs (the trunk's
  SBCs, a switch pool's `/24` in one entry); empty = anyone. INVITEs from elsewhere get
  `403` and no events. An entry phone cannot read stops it at start.

| Variable | Meaning | Default |
|---|---|---|
| `INBOUND_ANSWER_TIMEOUT` | ringing with no `answer`/`hangup` → `480`, `ended{unattended}` | `30s` |
| `RTP_IDLE_TIMEOUT` | no inbound RTP this long on an answered call → `ended{failed}` | `60s` |
| `SIP_INBOUND_ALLOW` | source IPs and CIDRs allowed to INVITE; empty = any | empty |
