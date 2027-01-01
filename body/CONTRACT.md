# body — contract

A body is one subject, a socket between the world and a head. It perceives through its own
senses, does what it is told, and records both on one stream. A head is whoever drives it (a
brain, a person through a page, a program); the body knows nothing of it. One process, the host,
carries many bodies.

```
 sound, light ─▶ ear, eye ─▶ hearing, sight ─events─▶ the body's stream ◀─ its acts ◀─ MCP ◀─ a head
 targets ◀─ mouth ◀─ speaking ◀─ speak_aloud                            held things ◀─ <thing>__<tool>
```

## 1. What it is

- It carries what its senses recognised, its `appearance` and its state (§2.9), and reads none of them.
- Nothing reaches its hearing or sight, or leaves its voice, but through an **organ** (§2.7): an
  ear, an eye, a mouth. An organ's address stays while the sessions behind it come and go.
- Who hears whom, what is around and where things are is for **whoever plays space**
  (`space/`, or an application) pairs the mouth, points sources at the organs, answers
  `look_around` and `go`, and moves things.
- It trusts whoever reaches its API.

HTTP refusals are plain text, `<code>: …`. An unknown body is `404 not_found`.

## 2. Walls

### 2.1 Senses: hearing, sight, proprioception

The body holds one session of each sense it has, opened never to idle out, with the same
arguments each time (§2.6). One that will not open is asked again every `BODY_RETRY`; one that closed
by itself is opened again.

Every event of its own sessions, of any type, goes onto its stream (§2.2), and of no other's.

**A sense that restarted** says nothing of it, so each is asked every `BODY_SENSE_CHECK` whether it
still has the session. Gone, it is opened again within that time of the sense's return. What came
meanwhile is lost, a `recognition-complete` or `session-closed` due too. While a sense does not
answer, its session is kept and its organ says `answers: false`.

**Proprioception** has no organ. The body tells it its state and all its hands hold (proprioception
CONTRACT §2) when its session opens and at each change, and what somebody else put there or took.
What was not taken is told again every `BODY_RETRY`.

### 2.2 Out: the body's stream

`body_<name>_events`, the envelope of [`contracts/events.md`](../contracts/events.md),
`ce_subject` the body's id, its latest `BODY_STREAM_MAXLEN` entries or so.

**Percepts** are as the sense wrote them (`ce_id`, `ce_type`, `ce_time`, `ce_traceparent`,
`data`), with `ce_source` `/bodies/<name>/<sense>`. All else has `ce_source` `/bodies/<name>`:

| `ce_type` | When | `data` |
|---|---|---|
| `body.act-start` | an act's turn came, before it is done | `act_id`, `tool`, `args`, `started_at`; `thing` when it is a held thing's tool, `tool` then the thing's own name |
| `body.act-complete` | it ended | the same, `ended_at`, `is_error`, `result` (`null` when failed), `error` the tool error's text when failed |
| `body.made` | the host made it | `{"body": <§2.4>, "anew": bool}`; anew: its organs are new and paired with nobody, perhaps at the same addresses |
| `body.let-go` | it was let go; the last entry | `{}` |
| `body.state-changed` | its state is another now, or none (§2.9) | `{"state", "was"}`, each `{"text", "since"}` or `null` |
| `body.sense-attached` | a session got behind an organ: what the organ takes now reaches the sense | `{"organ", "sense", "session_id"}` |
| `body.sense-detached` | that session closed or was found gone; nothing passes until the next attached | the same |
| `body.organ-opened`, `body.organ-closed` | an organ opened or closed | `{"organ"}` |
| `body.organ-paired`, `body.organ-unpaired` | a mouth's target changed | `{"organ": "mouth", "target", "to"?, "in"?}`, and `as` when paired with one |
| `body.organ-tapped`, `body.organ-untapped` | a tap changed | `{"organ", "tap", "to"?, "in"?}` |

- `act_id` pairs the two events of an act. Both carry the call's traceparent. A call refused before
  it runs (`bad_argument`, an unknown tool) has neither.
- The `result` of a held thing's tool is its structured content, or `{"content": […]}`.
- `body.made` may come after the first `body.sense-attached`.
- There is no `body.let-go` of a body made anew, nor when the host stops.

### 2.3 In: the head's MCP

Streamable HTTP, stateless, JSON responses, on `/bodies/<name>/mcp`. **One act runs at a time**, the
next waits. `_meta.traceparent` goes on to speaking, to space and to a held
thing. A head lists the tools before each thought: they change as things come and go.

| Tool | On a body with | Answer |
|---|---|---|
| `speak_aloud(text)` | a voice | `{spoken, completion_cause?, completion_reason?, listeners}`, once it is said |
| `look_around(organs?)` | an ear or an eye | `{asked}`: the organs asked, `ear` and `eye`, by default all it has. At once; what is there comes as percepts, if somebody plays space |
| `go(exit)` | (any) | `{exit}`, at once. Whether it led anywhere is perceived. `exit` is the last part of `urn:space:<place>:<exit>:` |
| `pick_up(thing)`, `drop(thing)`, `give(thing, to)` | a host with `SPACE_URL` | `{thing, to?}`, once it is so (§2.8). `to` is a body's name |
| `set_state(text)` | (any) | `{state}`, `null` when cleared, at once (§2.9) |
| `skip_turn()` | (any) | `{skipped: true}` |
| `<thing>__<tool>` | a held thing that has tools | the thing's own answer (§2.8) |

Tool errors begin with a code: `bad_argument`, `nothing_to_say`, `speaking`, `timeout`, `space`,
`thing`. What hands cannot do is told in plain words instead (§2.8).

**Which of these it has** is its application's to say: `{"allow": […], "deny": […]}`, in the spec
(§2.6) or by `PUT /bodies/{name}/tools`, which replaces the filter whole on the living body and
answers `200` with it (`GET` tells it). No `allow`: all; `[]`: none; `deny` wins. `*` stands for any
run of characters (`phone__*`); a name nothing has now is no error; one no tool could have is `400`.
An act left out is an unknown tool (`-32602`). A phrase already begun is finished.

**What `speak_aloud` answers.** `listeners` is how many targets the mouth had as it began.

| What came of it | Answer |
|---|---|
| said | speaking's `spoken` and `completion_cause` (speaking CONTRACT §3): `normal` when whole; one that failed in synthesis is a cause too, `error` |
| the mouth closed, or paired with nobody | `spoken: ""`, `listeners: 0`; not an error |
| cut by somebody who began to speak | `barge-in`, `spoken` the part that went out |
| not begun, somebody was speaking | `barge-in`, `spoken: ""`; after a wait, `completion_reason` says why in words |
| its caller cancelled | `cancelled`, `spoken` so far; recorded in the act, though nobody reads the answer |
| no letter or digit in it | error `nothing_to_say: …` |
| speaking failed, or refused it | error `speaking: …` |
| speaking died in the middle | error `speaking: gone in the middle of the phrase …; known to have been spoken: "…"`, the sentences that went out whole. About `BODY_SENSE_CHECK` after speaking is back, or three of them if it stays silent. Slow synthesis is not taken for this |
| not reported in `BODY_SPEAK_TIMEOUT` | error `timeout: …`; it may still be playing |

To cancel is to close the call's request (MCP 2026-07-28). An older client's
`notifications/cancelled` stops nothing. `pick_up`, `drop` and `give`, once asked of space, are
not cut short.

**Barge-in**, with `barge_in` in the spec. Somebody else is speaking from a
`speechrecog.start-of-input` of the body's ear, whose `source` is neither the mouth's SSRC nor a
name it is paired `as`, until its `recognition-complete`. It also ends when the ear is closed or its
session gone, or after 130 s (`BODY_SPEAK_TIMEOUT` and 10 s, if longer). Such speech cuts a phrase
(after hearing's `onset_ms`), and none begins meanwhile. On a phone line the echo of the body's own
voice has the line's SSRC, so it is somebody else's.

**Waiting for a pause**, with `pause_wait` over `0` too. A phrase called while somebody is speaking
waits for them to end, then for 0.3 to 1.3 s of nobody beginning, and is said whole.

- `pause_wait` bounds it all, from the act's turn. At the bound with nobody speaking it is said;
  else `completion_reason` is `not said, nobody heard it: urn:body:pasha was speaking, and no pause
  came in 20s` (`somebody`, for a source with no name).
- Cut before a word of it went out, it waits again within the same bound. Cut later, it is over.
- Cancelled, or its body let go, while it waits: `cancelled`.
- The caller waits that much longer: keep `pause_wait` + `BODY_SPEAK_TIMEOUT` under its own timeout.

**A phrase that grows**, for a head that passes on words as its model writes them. Calls of
`speak_aloud` with one `_meta.phrase` are one phrase and one act:

```json
{"name": "speak_aloud", "arguments": {"text": "Hello, who is th"},
 "_meta": {"phrase": {"id": "<the caller's>", "more": true}}}
```

| Call | Effect |
|---|---|
| `more: true` | opens the phrase, or adds to it: any text, half a word too. Answered at once: `open: true`, or the phrase's answer when it is already over, and then its text is not said |
| no `more` | the last text; answered for the whole phrase, and the same when called again within a minute. With an id not seen it is an ordinary call |
| `stop: true` | stops it, as does a cancelled call of it: `cancelled` |

It begins once it has a letter or digit. With no piece for `BODY_PHRASE_IDLE` the body closes it.
`BODY_SPEAK_TIMEOUT` counts from its last piece. `args.text` is the text so far in its
`body.act-start`, all of it in its `body.act-complete`.

**Resources**, `application/json`: `body://self` is §2.4. `body://now` is what its senses say is so
now (the last `*.current-state` of each), to have before a head at each thought and not to
remember: `[{"channel": "proprioception", "text": "In your hands now: rock.", "since": "…"}]`. A sense
with nothing to say is left out, and so is one that has not worded the last change within half a second.

### 2.4 `GET /bodies/<name>` (and `GET /body`)

```json
{"id": "0f6b…", "name": "a", "appearance": [{"type": "text", "text": "a tall woman in a grey coat"}],
 "ears": [{"audio_in": "body:46000", "hearing_in": "http://body:8080/bodies/a/ear/in", "open": true, "sense": true, "session": "hs-7f…"}],
 "eyes": [{"video_in": "body:46002", "sight_in": "http://body:8080/bodies/a/eye/in", "open": true, "sense": true, "session": "sg-2c…"}],
 "mouth": {"open": true, "targets": {"b": "body:46004"}, "words": {"b": "http://body:8080/bodies/b/ear/in"}},
 "held": [{"id": "phone", "description": "a black phone", "mcp": "http://phone:8080/mcp", "answers": true, "tools": ["phone__dial"],
           "counts": {"connects": 1, "lost": 0, "tools_left_out": 0, "updates": 3, "posted": 3, "dropped": 0, "errors": 0}}]}
```

`state` (§2.9) is absent when there is none. `sense`: a session is behind the organ now, `session`
its id. `ears` and `eyes` are empty, `mouth` absent, on a body without them. `words` and `taps` (on
an ear or an eye, §2.7) are absent when there are none. `held` is `null` when nobody told the body
what it holds; a thing's headers are never told. A thing with no MCP has `answers: false`, no tools
and no `counts`.

### 2.5 `GET /bodies/<name>/events`

The body's stream as [server-sent
events](https://html.spec.whatwg.org/multipage/server-sent-events.html). It starts after the entry
`Last-Event-ID` or `?from=<id>` names (`from=0`: from the beginning), else from now; a bad id is
`400`. `id:` is the Redis entry id, `data:` the entry as a CloudEvent in JSON; there is no `event:`
line. A comment line comes after 15 s of silence. When Redis fails the response ends: reconnect with
the last id.

`GET /health`: `{"status": "ok", "version", "bodies": {"<name>": counts}, "foreign", "errors"}`, and
`self` and `counts` of the env's body. A body's counts:

| Count | Of |
|---|---|
| `relayed`, `unlisted` | percepts; those of a type `unit.yaml` does not name |
| `opened`, `open_errors`, `lost` | sense sessions; `lost`: found gone |
| `acts`, `act_errors`, `barge_ins` | acts; phrases cut, or not begun because somebody was speaking |
| `errors` | reads, writes and calls that failed |
| `organs`, `held` | as in §2.7 and §2.4 |

`foreign` is events of sessions that are no body's here.

### 2.6 The host: `/bodies`

The host keeps nothing: after a restart it carries only what is `PUT` again.

**`PUT /bodies/{name}`**: a JSON spec, at most 1 MiB, unknown fields refused. A name here, as of a
target or a tap, is 1–63 of `a-z0-9_-`, a letter or digit first.

| Field | Meaning | Absent |
|---|---|---|
| `id` | the subject's uuid | uuid v5 (URL namespace) of `urn:units:body:<name>` |
| `appearance` | what an observer perceives of it: OpenAI content parts, each with a `type` | none |
| `description` | the same as one text part; not with `appearance`, and answered as `appearance` | |
| `senses` | of `hearing`, `sight`, `proprioception`, those the host has | none |
| `voice` | speaking's `voice_name`: it has a mouth | no mouth |
| `language` | hearing's and sight's language, ISO 639-1 | they guess |
| `hearing` | more arguments of hearing's `open` (hearing CONTRACT §2.1), passed as given; its `speech_language` wins over `language`; `idle_timeout_ms` is refused | hearing's defaults |
| `barge_in` | it gives way to others' speech (§2.3); needs `voice` and `hearing` | `false`: it talks on |
| `pause_wait` | how long a phrase waits for a pause (§2.3), a Go duration; over `0` only with `barge_in` | `BODY_PAUSE_WAIT` |
| `tools` | which acts it has at first (§2.3) | all |

| Answer | When |
|---|---|
| `201` | made |
| `200` | the same spec: nothing changes, a filter `PUT` since included. Another spec: made anew, its sessions and organs new, its stream the same |
| `400` `bad_spec: …` | refused, by hearing too (`bad_spec: hearing: …`); a body already there stays as it was |
| `503` | no organ ports left; one that was to be made anew is gone |

With `hearing` in the spec its session is opened inside the `PUT`. Hearing down, or silent for 10 s, is
no refusal: the body asks again.

The answer, and each item of `GET /bodies`: `{"name", "id", "spec", "body", "mcp", "events", "organs"}`,
the last four paths on this host.

**`DELETE /bodies/{name}`**: `204`. Its sessions and organs are closed; its stream stays
`BODY_STREAM_RETENTION` more, for a body made under that name by then. A host that stops lets no
body go.

### 2.7 Organs

An organ is a UDP place, given out as `BODY_ORGAN_HOST:<port>`: an ear one port, an eye an even one
(RTP) and the next (RTCP), a mouth one.

| Call | |
|---|---|
| `GET /bodies/{name}/organs` | by kind: `address`, `open`, `sense`, `session`, `targets`, `words`, `taps`, `counts`; `answers: false` while the sense does not answer |
| `PUT /bodies/{name}/ear`, `/eye`, `/mouth` `{"open": bool}` | `200`, the organ |
| `POST /bodies/{name}/ear/in`, `/eye/in` | the ready bus: a SenML pack for the sense |
| `PUT /bodies/{name}/ear/taps/{id}`, `/eye/taps/{id}` `{"to"?, "in"?}` | `201`, `200` when it was there; the organ |
| `PUT /bodies/{name}/mouth/targets/{id}` `{"to"?, "in"?, "as"?}` | the same |
| `DELETE` of a tap or a target | `204` |

An organ it has not is `404`. `to` is a `host:port`, resolved by the `PUT`; `in` an
`http(s)` URL; at least one is needed, and a bad one is `400`. `counts`: `in`, `out`, `errors`,
`dropped_closed`, `dropped_no_sense`, `dropped_no_target`, `dropped_bad` (not RTP), and a mouth's
`words_out`, `words_refused`.

**The ear and the eye** pass everything to their sense byte for byte, each source's SSRC kept. The
ready bus takes up to 16 MiB (`413`) and answers what the sense answers (hearing CONTRACT §4.2, sight
CONTRACT §4.2), but: `409 closed`, the organ is closed; `503 no_sense`, no session is behind it;
`502`, the sense did not answer. What an organ cannot pass on is dropped.

**A tap** is a device that gets a copy of what an ear or an eye takes: `to` its RTP (an eye's RTCP to
the port above), `in` its ready bus's packs, `POST`ed as they came.

- A closed organ gives it nothing; an open one does, whatever the sense behind it does.
- The sense never waits for it. What it does not take is lost: over 1024 packets or 8 packs behind is
  `dropped`; not sent, not `2xx`, or over 5 s is `errors`. Both, and `sent`, are in its `counts`.
- Packets keep their order, and packs theirs.
- It ends with the body, made anew too. An organ cannot tap itself (`400`); a longer ring is not
  noticed.

**The mouth** sends what speaking says (L16 at 48 kHz, speaking CONTRACT §4) to every target with a
`to`, under one SSRC of its own, made from the body's `id`, sequence and timestamp going on.

`as` is whom the mouth is to that target: a URN of `A-Za-z0-9:./_-`, at most 255 long. Each packet
there carries it as a CNAME header extension (hearing CONTRACT §4.1), so hearing names the voice by
it. Without it the voice is its SSRC.

**In words.** A target with an `in` (another body's `hearing_in`) is told what is said as SenML, with or
without the sound. It needs an `as` that ends in `:`, `/` or `.`. For each phrase:

| When | Record |
|---|---|
| its first sound goes out | `{"bn": as, "bt": now, "n": "start-of-input", "vs": "speech"}` |
| it is over | `{"bn": as, "bt": now, "n": "speech", "vs": spoken}`, blank when nothing was |

- Each is sent once, with 5 s to be taken. Who refused the first, or came after it, is not told that
  phrase. Who is taken away or re-aimed in the middle gets a blank end at once; so does everyone when
  the mouth closes or the body is let go.
- An ear given both hears a phrase twice, unless its `hearing` is `{"recognize": []}`.
- With `BODY_SILENT_VOICE`, a phrase begun while no target has a `to` is said in that voice, which
  makes no sound and takes as long. A target that takes the sound from the middle of it hears
  silence until the next phrase.

### 2.8 Hands: held things

A body holds up to `BODY_HANDS` things. Where a thing is, and who of two has it, is space's.

**The body asks space**, at `SPACE_URL` (space CONTRACT §6.2), with `by` its own name:

| Act | Call | Done |
|---|---|---|
| `pick_up` | `POST /things/{id}/take` `{"by"}` | `200` `{"id", "description"?, "mcp"?, "headers"?}` |
| `drop` | `POST /things/{id}/drop` `{"by"}` | `204` |
| `give` | `POST /things/{id}/give` `{"by", "to"}` | `204` |

Not done, the error is words for a model: the body's own (`Your hands are full: you hold
<thing>, <thing>.`, `You hold the <thing> already.`, `You hold no <thing>.`), or the `error` of space's
`409`. `space: …` is any other failure, or no answer in 20 s: the thing may have moved.

**Space tells the body**, each answered `204`:

| Call | Meaning |
|---|---|
| `PUT /bodies/{name}/held/{thing}` `{"description"?, "mcp"?, "headers"?, "by"?}` | it holds this now. With `by`, a gift: `409` when the hands are full. Without, it is so, room or none. One held already is told anew |
| `DELETE /bodies/{name}/held/{thing}` | it holds it no more; `404` when it did not |
| `PUT /bodies/{name}/held` `{"things": [{"id", …}]}` | all it holds; `[]`: nothing |
| `DELETE /bodies/{name}/held` | nobody says now what it holds |

A thing's id is 2–32 of `a-z0-9_-`, a letter first. `mcp` is an `http(s)` URL, absent for a thing
with no tools; `headers` go with every request to it and are kept in memory only. Else `400`. A body
made, anew too, holds nothing and does not know that it does, until it is told.

**A thing with an `mcp`**, a streamable HTTP server, is connected after the answer. Its
tools are then the body's, as `<thing>__<tool>`; one whose full name is not 1–64 of `a-zA-Z0-9_-`, or
whose input is no object, is left out (`tools_left_out`). It is asked for its tools every
`BODY_THING_CHECK`, and a change is told by `notifications/tools/list_changed`. While it does not
answer it has none, and is asked again every `BODY_RETRY`; a call that fails on the way is `thing: …`.

**What it shows**: the body subscribes to its resources, and posts each, when updated, to its own
eye's ready bus: `bn` `urn:thing:<id>:`, `is_state: true`.

| Content | Record |
|---|---|
| `text/*`, or text with no `mimeType` | `description`, `vs` the text |
| `image/jpeg`, `image/png` | `frame`, `vd` base64url |
| anything else | dropped |

So it comes back as the body's own percept. What a thing shows when picked up is not read until it is
next updated.

### 2.9 State

What the body is doing now, as others see it, beside an `appearance` that stays: `asleep, her head on
the desk`. One at a time; a body made, anew too, has none.

| Call | |
|---|---|
| `PUT /bodies/{name}/state` `{"text"}` | `200` `{"text", "since"}` |
| `DELETE /bodies/{name}/state` | `204` |

The head says it by `set_state(text)`, `""` to clear; the last to speak is right. `text` is 1–200
characters, else `400`, `bad_argument`, kept on one line without its last full stop. The same again
changes nothing and is no event.

It ends when another is said, when cleared, and when a `go` begins, wherever that leads. Nothing else
ends it: a head that forgets is seen writing at its desk while it carries things about, and one that
the world moves does there what it did. Nothing follows from the words: asleep, it hears and
acts as ever.

## 5. Config

A malformed value stops the start.

| Variable | Meaning | Default |
|---|---|---|
| `REDIS_ADDR` | the streams | required |
| `PORT` | everything over HTTP | `8080` |
| `HEARING_MCP_URL`, `SIGHT_MCP_URL`, `PROPRIOCEPTION_MCP_URL`, `SPEAKING_MCP_URL` | the units its bodies are made of | empty: no body here has that |
| `SPACE_URL` | where things are moved | empty: no `pick_up`, `drop`, `give` |
| `BODY_GROUP` | its consumer group on the units' streams; never shared by two hosts | `body_<BODY_NAME>`, or `bodies` |
| `BODY_URL` | the base `hearing_in` and `sight_in` are given out with | `http://body:<PORT>` |
| `BODY_ORGAN_HOST` | the host the organs are given out with | `body` |
| `BODY_ORGAN_PORT_MIN`, `BODY_ORGAN_PORT_MAX` | the organs' UDP ports, 4 to a whole body | `46000`, `46199` |
| `BODY_HANDS` | things a body holds; `0`: no bound | `2` |
| `BODY_SILENT_VOICE` | the `voice_name` of a phrase nobody takes the sound of (§2.7), `silent_any` | empty: its body's own |
| `BODY_SPEAK_TIMEOUT` | how long a phrase may take | `60s` |
| `BODY_PAUSE_WAIT` | `pause_wait` of a spec with none; `0`: a phrase does not wait | `0` |
| `BODY_PHRASE_IDLE` | how long a growing phrase waits for its next piece | `10s` |
| `BODY_RETRY` | between tries of a sense or a thing that does not answer | `2s` |
| `BODY_SENSE_CHECK` | how often a sense is asked for its session, and speaking while it says a phrase | `5s` |
| `BODY_THING_CHECK` | how often a held thing is asked for its tools | `10s` |
| `BODY_STREAM_RETENTION` | how long a let-go body's stream stays; `0`: for ever | `24h` |
| `BODY_STREAM_MAXLEN` | about how many entries a stream keeps; `0`: all | `10000` |

**A body from the env.** With `BODY_NAME` set one is made at start, with every sense the host has,
served at `/mcp` and `GET /body` too. Its spec is `BODY_ID`, `BODY_LANGUAGE`, `BODY_VOICE` (required
with `SPEAKING_MCP_URL`), and one of `BODY_APPEARANCE` (JSON), `BODY_APPEARANCE_FILE`,
`BODY_DESCRIPTION`, `BODY_DESCRIPTION_FILE`. `BODY_STREAM` names its stream otherwise.
