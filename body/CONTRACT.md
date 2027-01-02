# body — contract

A body is one subject, a socket between the world and a head. It perceives through its own
senses, does what it is told, and records both on one stream. A head is whoever drives it (a
brain, a person, a program); the body knows nothing of it. One process, the host, carries many.

```
 sound, light ─▶ ear, eye ─▶ hearing, sight ─events─▶ the body's stream ◀─ its acts ◀─ MCP ◀─ a head
 targets ◀─ mouth ◀─ speaking ◀─ speak_aloud                            held things ◀─ <thing>__<tool>
```

## 1. What it is

- It carries what its senses recognised, its `appearance` and its state (§2.9), and reads in them only
  what wakes it (§2.10).
- Nothing reaches its hearing or sight, or leaves its voice, but through an **organ** (§2.7): ear,
  eye, mouth. Its address stays while the sessions behind it come and go.
- **Whoever plays space** (`space/`, or an application) pairs the mouth, points sources at the
  organs, answers `look_around`, and moves things and bodies.
- It trusts whoever reaches it.

HTTP refusals are plain text, `<code>: …`. An unknown body is `404 not_found`.

## 2. Walls

### 2.1 Senses: hearing, sight, proprioception

The body holds one session of each sense it has, opened never to idle out, with the same
arguments each time (§2.6). One that will not open is asked again every `BODY_RETRY`; one that closed
is opened again. Every event of its own sessions, and no other's, goes onto its stream (§2.2), but
what it sleeps through (§2.10).

**A sense that restarted**: each is asked every `BODY_SENSE_CHECK` whether it still has the session.
Gone, it is opened again within that time of the sense's return. What came meanwhile is lost, a
`recognition-complete` or `session-closed` due too. Until it answers, its organ says `answers: false`.

**Proprioception** has no organ. The body tells it its state and all its hands hold (proprioception
CONTRACT §2) when its session opens and at each change, and what somebody else put there or took,
again every `BODY_RETRY` until it is accepted.

### 2.2 Out: the body's stream

`body_<name>_events`, the envelope of [`contracts/events.md`](../contracts/events.md),
`ce_subject` the body's id, its latest `BODY_STREAM_MAXLEN` entries or so.

**Percepts** are as the sense wrote them (`ce_id`, `ce_type`, `ce_time`, `ce_traceparent`,
`data`), with `ce_source` `/bodies/<name>/<sense>`. All else has `ce_source` `/bodies/<name>`:

| `ce_type` | When | `data` |
|---|---|---|
| `body.act-start` | an act's turn came, before it is done | `act_id`, `tool`, `args`, `started_at`; `thing` when it is a held thing's tool, `tool` then the thing's own name |
| `body.act-complete` | it ended | the same, `ended_at`, `is_error`, `result` (`null` when failed), `error` the tool error's text when failed |
| `body.made` | the host made it | `{"body": <§2.4>, "anew": bool}`; anew: its organs are new, paired with nobody, perhaps at the same addresses |
| `body.let-go` | it was let go; the last entry | `{}` |
| `body.state-changed` | its state is another now, or none (§2.9) | `{"state", "was"}`, each `{"text", "since", "asleep"?}` or `null` |
| `body.fell-asleep` | it fell asleep (§2.10) | `{"since", "by"}` |
| `body.woke` | it woke | `{"since", "by", "source"?, "text"}`: asleep since, what woke it, as it is told |
| `body.sense-attached` | a session got behind an organ: what it takes now reaches the sense | `{"organ", "sense", "session_id"}` |
| `body.sense-detached` | that session closed or was found gone | the same |
| `body.organ-opened`, `body.organ-closed` | an organ opened or closed | `{"organ"}` |
| `body.organ-paired`, `body.organ-unpaired` | a mouth's target changed | `{"organ": "mouth", "target", "to"?, "in"?}`, and `as` when paired with one |
| `body.organ-tapped`, `body.organ-untapped` | a tap changed | `{"organ", "tap", "to"?, "in"?}` |

- `act_id` pairs the two events of an act. Both carry the call's traceparent. A call refused before
  it runs (`bad_argument`, an unknown tool), or cancelled before its turn and so not done, has neither.
- A held thing's `result` is its structured content, or `{"content": […]}`.
- `body.made` may come after the first `body.sense-attached`.
- A body made anew, or a host that stops, gives no `body.let-go`.

### 2.3 In: the head's MCP

Streamable HTTP, stateless, JSON responses, on `/bodies/<name>/mcp`. **One act runs at a time**, the
next waits. `_meta.traceparent` goes on to speaking, space and a held thing. A head lists the tools
before each thought: they change. An act is done, or an error says why not, or its answer where it was
broken off.

| Tool | On a body with | Answer |
|---|---|---|
| `speak_aloud(text)` | a voice | `{spoken, completion_cause?, completion_reason?, listeners}`, once it is said |
| `look_around(organs?)` | an ear or an eye | `{asked}`: of `ear` and `eye`, by default all it has. At once; what is there comes as percepts, if somebody plays space |
| `go(exit)` | a host with `SPACE_URL` | `{exit}`, once it is through (§2.8). `exit` is the last part of `urn:space:<place>:<exit>:` |
| `pick_up(thing)`, `drop(thing)`, `give(thing, to)` | the same | `{thing, to?}`, once it is so (§2.8). `to` is a body's name |
| `set_state(text)` | (any) | `{state}`, `null` when cleared, at once (§2.9) |
| `fall_asleep(text?)`, `wake_up()` | (any), awake; asleep | `{state}`, at once (§2.10) |
| `skip_turn()` | (any) | `{skipped: true}` |
| `<thing>__<tool>` | a held thing that has tools | the thing's own answer (§2.8) |

Errors begin with a code: `bad_argument`, `asleep`, `nothing_to_say`, `speaking`, `timeout`,
`space`, `thing`, `cancelled`; but see §2.8.

**Which of these it has** is its application's to say: `{"allow": […], "deny": […]}`, in the spec
(§2.6) or by `PUT /bodies/{name}/tools`, which replaces it whole on the living body: `200`, the filter
(`GET` tells it). No `allow`: all; `[]`: none; `deny` wins. `*` is any run of
characters (`phone__*`); a name nothing has now is no error; one no tool could have is `400`. An act
left out is an unknown tool (`-32602`). A phrase begun is finished.

**What `speak_aloud` answers.** `listeners` is how many targets the mouth had as it began.

| What came of it | Answer |
|---|---|
| said | speaking's `spoken` and `completion_cause` (speaking CONTRACT §3): `normal` when whole, `error` when synthesis failed after a part |
| synthesis failed, nothing out | error `speaking: the voice failed, and nothing was said` |
| the mouth closed, or paired with nobody | `spoken: ""`, `listeners: 0`; not an error |
| cut by somebody's speech | `barge-in`, `spoken` the part that went out |
| not begun, somebody was speaking | `barge-in`, `spoken: ""`; after a wait, `completion_reason` says why in words |
| its caller cancelled | `cancelled`, `spoken` so far, in the act's event |
| no letter or digit in it | error `nothing_to_say: …` |
| speaking failed, or refused it | error `speaking: …` |
| speaking died in the middle | error `speaking: gone in the middle of the phrase …; known to have been spoken: "…"`, the sentences that went out whole |
| not reported in `BODY_SPEAK_TIMEOUT` | error `timeout: …`; it may still be playing |

To cancel is to close the call's request (MCP 2026-07-28); `notifications/cancelled` stops nothing.
`pick_up`, `drop`, `give` and `go`, once asked of space, are not cut short.

**Barge-in**, with `barge_in` in the spec. Somebody else is speaking from a
`speechrecog.start-of-input` of the body's ear, whose `source` is neither the mouth's SSRC nor a
name it is paired `as`, until its `recognition-complete`, the ear closed or its
session gone, or 130 s (`BODY_SPEAK_TIMEOUT` and 10 s, if longer). Such speech cuts a phrase
(after hearing's `onset_ms`), and none begins meanwhile. Its own echo on a phone line is somebody else's.

**Waiting for a pause**, with `pause_wait` too. A phrase called while somebody is speaking waits for
them to end, then for 0.3 to 1.3 s of nobody beginning.

- `pause_wait` bounds it all, from the act's turn. At the bound it is said if nobody is speaking;
  else `completion_reason` is `not said, nobody heard it: urn:body:pasha was speaking, and no pause
  came in 20s` (`somebody`, for a source with no name).
- Cut before a word of it went out, it waits again within the bound. Cut later, it is over.
- Cancelled, or its body let go, while it waits: `cancelled`.
- Keep `pause_wait` + `BODY_SPEAK_TIMEOUT` under the caller's timeout.

**A phrase that grows**, as a head's model writes it. Calls of `speak_aloud` with one `_meta.phrase`
are one phrase and one act:

```json
{"name": "speak_aloud", "arguments": {"text": "Hello, who is th"},
 "_meta": {"phrase": {"id": "<the caller's>", "more": true}}}
```

| Call | Effect |
|---|---|
| `more: true` | opens the phrase, or adds to it: half a word too. Answered at once: `open: true`, or, its text not said, the phrase's answer when it is over |
| no `more` | the last text; answered for the whole phrase, and again within a minute. With an id not seen, an ordinary call |
| `stop: true` | stops it, as does a cancelled call of it: `cancelled` |

It begins with its first letter or digit. With no piece for `BODY_PHRASE_IDLE` it is closed.
`BODY_SPEAK_TIMEOUT` counts from its last piece. `args.text` is the text so far in its
`body.act-start`, all of it in its `body.act-complete`.

**Resources**, `application/json`: `body://self` is §2.4. `body://now` is what its senses say is so
now (the last `*.current-state` of each), for each thought and not to remember: `[{"channel": "proprioception", "text": "In your hands now: rock.", "since": "…"}]`. A sense
with nothing to say, or not within half a second of a change, is left out.

### 2.4 `GET /bodies/<name>` (and `GET /body`)

```json
{"id": "0f6b…", "name": "a", "appearance": [{"type": "text", "text": "a tall woman in a grey coat"}],
 "ears": [{"audio_in": "body:46000", "hearing_in": "http://body:8080/bodies/a/ear/in", "open": true, "sense": true, "session": "hs-7f…"}],
 "eyes": [{"video_in": "body:46002", "sight_in": "http://body:8080/bodies/a/eye/in", "open": true, "sense": true, "session": "sg-2c…"}],
 "mouth": {"open": true, "targets": {"b": "body:46004"}, "words": {"b": "http://body:8080/bodies/b/ear/in"}},
 "hands": 2,
 "held": [{"id": "phone", "description": "a black phone", "mcp": "http://phone:8080/mcp", "answers": true, "tools": ["phone__dial"],
           "counts": {"connects": 1, "lost": 0, "tools_left_out": 0, "updates": 3, "posted": 3, "dropped": 0, "errors": 0}}]}
```

`state` (§2.9) is absent when there is none. `sense`: a session is behind the organ now, `session`
its id. `ears` and `eyes` may be empty, `mouth`, `words` and `taps` (on
an ear or an eye, §2.7) absent. `hands` is `BODY_HANDS`; `held`
`null` while nobody says what it holds; a thing's headers are never told. A thing with no MCP has `answers: false`, no tools
and no `counts`.

### 2.5 `GET /bodies/<name>/events`

The body's stream as [server-sent
events](https://html.spec.whatwg.org/multipage/server-sent-events.html). It starts after the entry
`Last-Event-ID` or `?from=<id>` names (`from=0`: from the beginning), else from now; a bad id is
`400`. `id:` is the Redis entry id, `data:` the entry as a CloudEvent in JSON, with no `event:`
line. When Redis fails the response ends.

`GET /health`: `{"status": "ok", "version", "bodies": {"<name>": counts}, "foreign", "errors"}`, and
`self` and `counts` of the env's body. A body's counts:

| Count | Of |
|---|---|
| `relayed`, `unlisted` | percepts; those of a type `unit.yaml` does not name |
| `slept_through` | percepts that came asleep and did not wake it |
| `opened`, `open_errors`, `lost` | sense sessions; `lost`: found gone |
| `acts`, `act_errors`, `barge_ins` | acts; phrases cut or not begun for somebody's speech |
| `errors` | reads, writes and calls that failed |
| `organs`, `held` | as in §2.7 and §2.4 |

`foreign` is events of sessions that are no body's here.

### 2.6 The host: `/bodies`

The host keeps nothing over a restart.

**`PUT /bodies/{name}`**: a JSON spec, at most 1 MiB, unknown fields refused. A name here, as of a
target or a tap, is 1–63 of `a-z0-9_-`, a letter or digit first.

| Field | Meaning | Absent |
|---|---|---|
| `id` | the subject's uuid | uuid v5 (URL namespace) of `urn:units:body:<name>` |
| `appearance` | how it looks: OpenAI content parts, each with a `type` | none |
| `description` | the same as one text part; not with `appearance`, and answered as `appearance` | |
| `senses` | of `hearing`, `sight`, `proprioception`, those the host has | none |
| `voice` | speaking's `voice_name`: it has a mouth | no mouth |
| `language` | hearing's and sight's language, ISO 639-1 | they guess |
| `hearing` | more arguments of hearing's `open` (hearing CONTRACT §2.1), passed as given; its `speech_language` wins over `language`; `idle_timeout_ms` is refused | hearing's defaults |
| `barge_in` | it gives way to others' speech (§2.3); needs `voice` and `hearing` | `false` |
| `pause_wait` | how long a phrase waits for a pause (§2.3), a Go duration; over `0` only with `barge_in` | `BODY_PAUSE_WAIT` |
| `wake_words` | what wakes it, said aloud (§2.10): up to 64 words or phrases, `*` any run of letters (`Алис*`); `[]`: nothing said does | its name |
| `tools` | which acts it has at first (§2.3) | all |

| Answer | When |
|---|---|
| `201` | made |
| `200` | the same spec: nothing changes, a filter `PUT` since included. Another: made anew, its stream the same |
| `400` `bad_spec: …` | refused, by hearing too (`bad_spec: hearing: …`); a body already there stays as it was |
| `503` | no organ ports left; one to be made anew is gone |

With `hearing` in the spec its session is opened inside the `PUT`. Hearing down, or silent for 10 s, is
no refusal.

The answer, and each of `GET /bodies`: `{"name", "id", "spec", "body", "mcp", "events", "organs"}`, the
last four paths here.

**`DELETE /bodies/{name}`**: `204`. Its stream stays `BODY_STREAM_RETENTION` more, for a body made
under that name by then.

### 2.7 Organs

An organ is a UDP place, `BODY_ORGAN_HOST:<port>`: an ear one port, an eye an even one (RTP) and the
next (RTCP), a mouth one.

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

**The ear and the eye** pass everything to their sense byte for byte. The ready bus takes up to
16 MiB (`413`) and answers what the sense answers (hearing CONTRACT §4.2, sight CONTRACT §4.2), but:
`409 closed`, the organ is closed; `503 no_sense`, no session is behind it; `502`, the sense did not
answer.

**A tap** gets a copy of what an ear or an eye takes: `to` its RTP (an eye's RTCP to
the port above), `in` its ready bus's packs, `POST`ed as they came.

- A closed organ gives it nothing; an open one does, sense or no sense.
- What it does not take in time is lost. Its `counts`: `sent`, `dropped`, `errors`.
- It ends with the body, made anew too. An organ cannot tap itself (`400`).

**The mouth** sends what speaking says (L16 at 48 kHz, speaking CONTRACT §4) to every target with a
`to`, under one SSRC made from the body's `id`.

`as` is whom the mouth is to that target: a URN of `A-Za-z0-9:./_-`, at most 255 long. Each packet
carries it as a CNAME header extension (hearing CONTRACT §4.1), and hearing names the voice by it, else
by its SSRC.

**In words.** A target with an `in` (another body's `hearing_in`) is told what is said as SenML. It needs an `as` that ends in `:`, `/` or `.`. For each phrase:

| When | Record |
|---|---|
| its first sound goes out | `{"bn": as, "bt": now, "n": "start-of-input", "vs": "speech"}` |
| it is over | `{"bn": as, "bt": now, "n": "speech", "vs": spoken}`, blank when nothing was |

- Each is sent once, with 5 s to be taken. Who refused the first, or came after it, is not told that
  phrase. Who is taken away or re-aimed in the middle gets a blank end at once, as all do when the
  mouth closes or the body is let go.
- An ear given both hears a phrase twice, unless its `hearing` is `{"recognize": []}`.
- With `BODY_SILENT_VOICE`, a phrase begun while no target has a `to` is said in that voice, soundless
  and as long. Who takes the sound from the middle of it hears silence until the next phrase.

### 2.8 Hands: held things

Where a thing is, and the body, space alone knows; it keeps to `BODY_HANDS`.

**Its acts ask space**, at `SPACE_URL` (space CONTRACT §6.2), `by` its own name:

| Act | Call | Done |
|---|---|---|
| `pick_up` | `POST /things/{id}/take` `{"by"}` | `204` |
| `drop` | `POST /things/{id}/drop` `{"by"}` | `204` |
| `give` | `POST /things/{id}/give` `{"by", "to"}` | `204` |
| `go` | `POST /occupants/{name}/go` `{"from", "exit"}` (§6.5); `from` is where `GET /occupants/{name}` had it at the call | `200` |

Refused, the error is that of space's `409`, words for a model. `space: …` is any other
failure, or 20 s without answer: it may be done.

**What it holds** is what space answers to `GET /occupants/{name}/held` (space CONTRACT §6.3); in no
world, `null`. It asks when made, after each act above, every `BODY_THING_CHECK`, and at
`POST /bodies/{name}/held` (no content, `204`). While space is silent its last answer
stands. A change that is not the body's own act is somebody else's (§2.1, §2.10).

**With no `SPACE_URL`** whoever runs the host tells the body, each answered `204`; with one, `409
space_knows: …`. Without one the `POST` is `409 no_space: …`.

| Call | Meaning |
|---|---|
| `PUT /bodies/{name}/held/{thing}` `{"description"?, "mcp"?, "headers"?, "by"?}` | it holds this now. With `by`, a gift: `409` when the hands are full. One held already is told anew |
| `DELETE /bodies/{name}/held/{thing}` | it holds it no more; `404` when it did not |
| `PUT /bodies/{name}/held` `{"things": [{"id", …}]}` | all it holds; `[]`: nothing |
| `DELETE /bodies/{name}/held` | nobody says now what it holds |

A thing's id is 2–32 of `a-z0-9_-`, a letter first. `mcp` is an `http(s)` URL, absent for a thing
with no tools; `headers` go with every request to it. Else `400`.

**A thing with an `mcp`**, a streamable HTTP server, is connected after the answer. Its
tools are then the body's, as `<thing>__<tool>`; one whose full name is not 1–64 of `a-zA-Z0-9_-`, or
whose input is no object, is left out (`tools_left_out`). It is asked for its tools every
`BODY_THING_CHECK`, and at its `notifications/tools/list_changed`. While it does not
answer it has none, and is asked again every `BODY_RETRY`; a call that fails on the way is `thing: …`.

- A tool's `_meta` is passed on: there it says that its act gives way (brain CONTRACT §3.3).
- A call cancelled is cancelled at the thing and ends at once, `cancelled: …`. A server without
  sessions sees its request closed (go-sdk: `PropagateRequestCancellation`).
- A thing taken away ends its act: `thing: you do not hold the book any more`.

**What it shows**: the body posts each of its resources, when updated, to its own eye's ready bus: `bn` `urn:thing:<id>:`, `is_state: true`.

| Content | Record |
|---|---|
| `text/*`, or text with no `mimeType` | `description`, `vs` the text |
| `image/jpeg`, `image/png` | `frame`, `vd` base64url |
| anything else | dropped |

Nothing is read before an update.

### 2.9 State

What the body is doing now, as others see it: `sitting at a desk, writing`. One at a time; a body
made, anew too, has none.

| Call | |
|---|---|
| `PUT /bodies/{name}/state` `{"text"}` | `200` `{"text", "since"}` |
| `DELETE /bodies/{name}/state` | `204` |

The head says it by `set_state(text)`, `""` to clear; the last to speak is right. `text` is 1–200
characters, else `400`, `bad_argument`, kept on one line without its last full stop. The same again
is no event.

It ends when another is said, when cleared, and by a `go` that went; not when the world moves it.

### 2.10 Sleep

A state the body goes by: it has `asleep: true`, for machines, and its text is `asleep`, or
`asleep, <text>`.

| By | Falls asleep | Wakes |
|---|---|---|
| its head | `fall_asleep(text?)` | `wake_up()` |
| its application | `POST /bodies/{name}/sleep` `{"text"?}`: `200`, the state | `POST /bodies/{name}/wake` `{"why"?}`: `204` |

Asked again, nothing changes. Asleep:

- No percept (`*.start-of-input`, `*.recognition-complete`) goes onto its stream, so its head is not
  asked and remembers nothing. Organs, taps and all other events go on.
- `wake_up` is its one tool; another call, one that waited its turn too, is the error `asleep: …`.
  One begun is finished.
- Another state is `409 asleep: …`.

| `by` | What wakes it |
|---|---|
| `words` | another's speech, no `is_state`, with one of its `wake_words`, whole, in any case |
| `hand` | a thing given, put into its hand or taken (§2.8) |
| `thing` | whatever a held thing shows its eye: a `silent` phone rings its alarms only |
| `itself`, `host` | its head; its application |

The percept that woke it follows `body.woke`. Its proprioception, if it has one, tells it: `You wake
up: tikhon said “Alice”. You slept for 8 h 50 min; what went on around you meanwhile you do not know.`
(`why` in the place of `tikhon said…`).

- A head asked only on a percept, as at a plain seat, gets no turn to `wake_up` in: its page calls
  `/wake`.
- A head that thinks on after acting stops at `body.fell-asleep`, or wakes at once.

## 5. Config

A malformed value stops the start.

| Variable | Meaning | Default |
|---|---|---|
| `REDIS_ADDR` | the streams | required |
| `PORT` | everything over HTTP | `8080` |
| `HEARING_MCP_URL`, `SIGHT_MCP_URL`, `PROPRIOCEPTION_MCP_URL`, `SPEAKING_MCP_URL` | the units its bodies are made of | empty: none has that |
| `SPACE_URL` | space (§2.8) | empty: no `pick_up`, `drop`, `give`, `go` |
| `BODY_GROUP` | its consumer group; never shared by two hosts | `body_<BODY_NAME>`, or `bodies` |
| `BODY_URL` | the base `hearing_in` and `sight_in` are given out with | `http://body:<PORT>` |
| `BODY_ORGAN_HOST` | the host the organs are given out with | `body` |
| `BODY_ORGAN_PORT_MIN`, `BODY_ORGAN_PORT_MAX` | the organs' UDP ports, 4 to a whole body | `46000`, `46199` |
| `BODY_HANDS` | things it holds; `0`: no bound | `2` |
| `BODY_SILENT_VOICE` | the voice of a phrase nobody takes the sound of (§2.7), `silent_any` | empty: its body's own |
| `BODY_SPEAK_TIMEOUT` | the longest phrase | `60s` |
| `BODY_PAUSE_WAIT` | `pause_wait` of a spec with none | `0` |
| `BODY_PHRASE_IDLE` | a growing phrase's wait for its next piece | `10s` |
| `BODY_RETRY` | between tries of what is silent | `2s` |
| `BODY_SENSE_CHECK` | how often a sense, and speaking in a phrase, is asked for its session | `5s` |
| `BODY_THING_CHECK` | the same of a held thing's tools, and of what is held | `10s` |
| `BODY_STREAM_RETENTION` | how long a let-go body's stream stays; `0`: for ever | `24h` |
| `BODY_STREAM_MAXLEN` | about how many entries it keeps; `0`: all | `10000` |

**A body from the env.** With `BODY_NAME` set one is made at start, with every sense the host has, at
`/mcp` and `GET /body` too. Its spec is `BODY_ID`, `BODY_LANGUAGE`, `BODY_VOICE` (required
with `SPEAKING_MCP_URL`), and one of `BODY_APPEARANCE` (JSON), `BODY_APPEARANCE_FILE`,
`BODY_DESCRIPTION`, `BODY_DESCRIPTION_FILE`. `BODY_STREAM` names its stream otherwise.
