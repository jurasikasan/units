# body — contract

Revision 25 (UNIT-295): a body with `barge_in` may wait for a pause: a `speak_aloud` called while
somebody else is speaking waits for them to finish, for at most `pause_wait` (a spec's, §2.6;
`BODY_PAUSE_WAIT` for the host, §5), and is then said whole (§2.3). One that found no pause says
so in words, `completion_reason`, beside the `completion_cause` and `spoken` it always had. Not
set, or `0`: as before, not begun and answered at once. Whoever sets it keeps it, with
`BODY_SPEAK_TIMEOUT`, under its heads' own act timeout.
Revision 24 (UNIT-292): a phrase whose mouth has no target of sound, only of words, may be said in a
voice that makes none, `BODY_SILENT_VOICE` (§2.7, §5): nobody listens, nothing is synthesised. Not
set, every phrase is in its body's own voice, as before. Nothing to change for a head or in speaking.
Revision 23 (UNIT-293): speaking that died in the middle of a phrase is noticed (§2.3): the act ends
with an error, `speaking: gone in the middle of the phrase …`, within `BODY_SENSE_CHECK` and a second
of its answering again, or of some 20 s of its not answering, where it waited out
`BODY_SPEAK_TIMEOUT`; who was told in words that the phrase began is told what is known to have been
spoken (§2.7). Slow synthesis is not taken for it. Nothing to change in speaking, nor for a head.
Revision 22 (UNIT-285): a sense restarted without a word is noticed, and its session opened
again, within `BODY_SENSE_CHECK` (5 s) of its answering again (§2.1): the body asks the
session's ready input. Until then the organ's view says `answers: false` (§2.7); each session
found gone is counted, `lost` (§2.5). A pack posted to a session the sense no longer has is
`503 no_sense`, as with no session, where the sense's own `404` or `410` was passed on. Nothing
to change in the senses, nor for who plays space.
Revision 21 (UNIT-291): the mouth has a ready bus: a target may be told what it says in words,
`in`, beside its sound or instead of it (§2.7) — that it began, then what was spoken — so
one body hears another with nothing recognised. A target with a `to` only is as before.
Needs hearing's revision 20 at the ears it is aimed at. An input open on the ear is now taken
as open for 130 s or more without its end (30 s before), and a closed ear holds the mouth back no more
(§2.3).
Revision 20 (UNIT-288): the ear and the eye may be tapped (§2.7): a device attached to one gets
a copy of what it takes, byte for byte — its RTP, its ready bus's packs, or both — and only
listens. A body nobody taps is as before.
Revision 19 (UNIT-284): a head goes through an exit of the place its body is in, `go(exit)`
(§2.3), an act space answers as it answers `pick_up`. **Every body offers one tool more**:
where nobody plays space, or on foot is no way to go, take it away (`tools`, `deny`). Release
space first (its revision 12): an earlier one passes the act over, and nothing comes of it.
Revision 18 (UNIT-277): whoever pairs the mouth may say whom it is to that target, `as`
(§2.7): the mouth's packets there carry it, and hearing names the voice by it instead of its
SSRC. Its own voice is known by that name too (§2.3). Without `as` nothing changes.
Revision 17 (UNIT-258): what a held thing shows goes to the eye marked `is_state: true`
(§2.8): an update that changed nothing on its screen is nothing new to a mind.
Revision 16 (UNIT-255): which acts a body has, of those it could have, is its application's
to say: a spec's `tools`, an allow list and a deny list (§2.3, §2.6), and while the body
lives `PUT /bodies/{name}/tools`, which touches nothing else. A body with neither is as before.
Revision 15 (UNIT-242): a phrase that grows. `speak_aloud` calls that carry the same
`_meta.phrase` id are one phrase and one act: the first opens it, those with `more` feed it
and are answered at once, the one without `more` closes it and is answered when it is
spoken (§2.3) — for a head that hands on its model's words as they are written. Speaking
cuts it into sentences (its `speak` with `more`, `append`). A call with no `_meta.phrase`
is as before.
Revision 14 (UNIT-232): a `speak_aloud` its caller cancels stops the phrase through
speaking's `stop` and answers what speaking says of it — `completion_cause` `cancelled`,
`spoken` so far —, which its act carries (§2.3); before, the phrase played on. A call's
cancel reaches the body as its caller closing the request (MCP 2026-07-28).
Revision 13 (UNIT-231): a body with `barge_in` does not begin a phrase over someone already
speaking: while another's speech input is open on its ear (its `start-of-input` came, its
`recognition-complete` not yet), `speak_aloud` says nothing and answers `barge-in`, `spoken`
empty (§2.3). Whether an echo of its own previous phrase may hold the next one back is
open, with UNIT-226.
Revision 12 (UNIT-230): an act's start is told on the body's stream, before it is done:
`body.act-start`, paired with its `body.act-complete` by an `act_id` the body makes (§2.2).
While a phrase is being said, whoever reads the stream knows the mouth is busy.
Revision 11 (UNIT-223): a body says which session of its senses is behind each organ:
`body.sense-attached` and `body.sense-detached` carry its `session_id` (§2.2), the ear's and
the eye's `session` in `GET /bodies/<name>`, `GET /body` and `…/organs` (§2.4, §2.7). Whoever
made a body learns its hearing session's id before any audio, and the new one each time the
sense is opened again.
Revision 10 (UNIT-222): a body's stream is capped: every write to it — percept, act, life
event — trims it to about `BODY_STREAM_MAXLEN` entries (default `10000`, `0` no cap,
§2.2), so a body that lives for weeks keeps its latest, not all it ever perceived.
Revision 9 (UNIT-220): a let-go body's stream no longer lives for ever: `DELETE` sets it to
expire after `BODY_STREAM_RETENTION` (default a day, `0` for ever), so many short-lived
bodies — one per call — leave nothing behind once it passes; a body made again under that
name before then keeps it (§2.6).
Revision 8 (UNIT-218): a body may be cut off (`barge_in`, §2.6): while a phrase plays, its
ear's hearing reporting someone else beginning to speak makes it call speaking's
`barge_in_occurred` (§2.3) — MRCP's own reflex —, and `speak_aloud` answers what speaking
says of the phrase: `completion_cause` `barge-in`, `spoken` how far it got. Its own voice
heard back does not cut it. Off by default.
Revision 7 (UNIT-216): a spec may carry hearing's `open` arguments (`hearing`, §2.6), passed
as given on every open — so one hearing session per body hears what its owner asks
(keys, tones, level, quality, voice, sound) —, and arguments hearing refuses are the spec's
`bad_spec`; every event of the body's own sessions is republished (§2.1), not only
speech's and sight's.
Revision 6 (UNIT-148): the body has hands (§2.8). Whoever plays space puts a thing — any
MCP server over streamable HTTP — into them; the body offers its tools on its own `/mcp`
as `<thing>__<tool>`, records every call as its act, and carries what the thing shows to
its eye, the thing named as the source. A head asks for a thing with `pick_up`, `drop`,
`give` (§2.3): acts space answers, as it answers `look_around`.
Revision 5 (UNIT-144, UNIT-145): the body tells its own life on its stream — made, let go, a
sense attached to an organ or detached (§2.2) — so whoever plays space reads one stream
instead of asking every body; and a head may `look_around` (§2.3): an act whoever plays
space answers with what is there.
Revision 4 (UNIT-138, UNIT-139, UNIT-140): the body has organs — an ear, an eye, a mouth
(§2.7). Everything that reaches a sense or leaves the ability goes through one: its
addresses, not its senses', are what it tells; they stay put while sessions come and go.
The mouth sends to whatever it is paired with; earshot is gone — who hears whom is space's.
Revision 3 (UNIT-122): one process carries many bodies, made, changed and let go through an
API (§2.6); each lives under `/bodies/<name>/`. A body named in the env is made at start as
before.
Revision 2 (UNIT-127): its stream over HTTP for a head outside the inside network (§2.5).
Revision 1 (UNIT-119): the body, a socket between the world and a head. It sees, hears,
and does what it is given — then two things: speak aloud, and skip the turn.

```
 sound, light ──▶ ear / eye ──relay──▶ hearing / sight session ─events─▶ body's stream ◀─ its acts
 (RTP, SenML)     (its organs:                                                            │
                   GET /body)  ◀── what a held thing shows (SenML)       MCP tools for a head
 targets ◀──────── mouth ◀──RTP── speaking ◀── speak_aloud ◀──────────────────────────────┤
 (paired by space)                               held things (MCP) ◀── <thing>__<tool> ◀─┘
                                                 GET /bodies/<name>/events: the stream, over HTTP
```

A head is whoever drives it — a model through `brain/`, Claude as a puppet, a person
through a page — and the body knows none of them: the same MCP tools and the same stream
for all. Its tools are its own acts and those of the things it holds (§2.8): a phone,
a chat are not the body but things in the world it may hold; *how* an act is done is the
body's own, automatic, not the head's thinking.

Each body is one subject: its `id`. A process — the host (§2.6) — carries as many as are
declared; each has the walls below, and §2 names exactly what crosses them; nothing else
does. What the env names (`BODY_*`) is the one body made from the env; a spec says the same
for a body made through the API.

## 1. What it is

- **Self.** What an observer perceives of this subject, its `appearance` — OpenAI content
  parts (`text`, `image_url` with a `data:` URL, …), as space's location sources are —
  served with its id, name and where its senses take input (§2.4). The body reads nothing
  in it: whoever plays space shows it to the others' senses (space CONTRACT §3).
- **Organs** (§2.7). An ear with hearing, an eye with sight, a mouth with a voice: each a
  place of its own, and nothing reaches a sense, or leaves the ability, past one.
- **Senses.** On start the body opens one session of hearing, of sight and of
  proprioception, each only when its URL is configured. What they answer — `audio_in`/`hearing_in`,
  `video_in`/`sight_in` — is where its ear and eye pass on what reaches them; nobody
  else is told. A session is opened never to idle out:
  silence is heard and darkness seen too, so a body left in silence keeps its ear and eye
  where they are. A session that closes by itself (a failure), or is gone because its sense
  restarted, is opened again; a sense that will not open is asked again every `BODY_RETRY`. On
  shutdown the body closes its sessions.
- **Its own perception, and only its own.** Of the senses' streams the body keeps the
  events whose `ce_subject` is one of its sessions and republishes them onto its stream.
  A head reads only that stream: it never sees another body's perception.
- **Acts**, as MCP tools (§2.3). The list is the body's to declare; a head lists it.
- **Hands** (§2.8): what it holds, and how much fits. The tools of a thing that is an MCP
  server are among its acts, what it shows reaches its eye. Where things are is space's.
- **The sense of itself**: what it holds, and what was put into its hands or taken from them
  by somebody else, the body tells its own proprioception, which puts it in words (§2.1).
- **What it did** goes onto the same stream, so a head and an observer see its acts
  beside its percepts.

## 2. Walls

### 2.1 Senses: hearing, sight, proprioception

MCP over streamable HTTP (the official Go SDK) at `HEARING_MCP_URL`, `SIGHT_MCP_URL`,
`PROPRIOCEPTION_MCP_URL`.

| Call | Arguments sent | Read from the answer |
|---|---|---|
| hearing `open` | the spec's `hearing` (§2.6) as given; `idle_timeout_ms` = `0` (never idles out); `speech_language` = `BODY_LANGUAGE` or the spec's `language`, when set and `hearing` names none | `session_id`, `audio_in` |
| sight `open` | `idle_timeout_ms` = `0` (never idles out); `language` = `BODY_LANGUAGE`, when set | `session_id`, `video_in`, `sight_in` |
| proprioception `open` | `idle_timeout_ms` = `0` | `session_id`, `proprioception_in` |
| each `close` | `session_id` | nothing (on shutdown) |

The same arguments on every `open` of a body's life: a session reopened after closing by
itself hears as the first did. With `hearing` in the spec, its first `open` is made by the
`PUT` itself, before anything is let go or made: an answer `bad_argument` or
`unsupported_recognizer` is the spec's refusal (§2.6); any other failure (hearing down, at
`capacity`, no answer in 10 s) is not the spec's — the body is made and asks again every
`BODY_RETRY`, as for any sense.

Their streams, `hearing_events`, `sight_events` and `proprioception_events`, read once for every body of the host
by its consumer group `BODY_GROUP` from the host's start (a new group starts at the
stream's end), each entry handed to the body whose session it is about. Read from an
entry: `ce_subject`, `ce_type`; and to republish, `ce_id`, `ce_time`, `ce_traceparent`,
`data` as they are. Every entry is acknowledged once looked at.

- An entry whose `ce_subject` is no body's session here: passed over, counted (the host's
  `foreign`).
- One of its sessions', of any type: republished (§2.2). What a session was asked to
  recognise is what reaches the body's stream: a body that asked for speech only gets
  `speechrecog.*`, one whose spec asked for keys and tones gets `dtmfrecog.*` and
  `tonerecog.*` too. The types the senses' contracts name today are below and in the
  manifest; one of another type is republished all the same and counted (`unlisted`), so
  a manifest lagging behind a sense shows.
- `*.session-closed` of its session: republished, then the session is forgotten and its
  sense opened again; its organ passes on to the new session, its own address unchanged.

**A sense that restarted** (or crashed) keeps no session and says nothing of it. So every
`BODY_SENSE_CHECK` the body asks after each session it holds, at its ready input
(`hearing_in`, `sight_in`, `proprioception_in`): it `POST`s a pack of no records, `[]`. A sense that has the session
refuses that (`400`), and nothing is perceived or counted of it; one that has not answers `404
unknown_session` (or `410`, closed). The same answer to any other pack tells it at once.

- **Gone**: counted (`lost`), told as `body.sense-detached`, and opened again with the same
  arguments, `body.sense-attached`. The body, its organs' addresses, their taps, whoever is
  paired with them and the labels its percepts carry (`ce_source`, `ce_subject`) stay.
- **How soon**: within `BODY_SENSE_CHECK` of the sense answering again, and the moment an
  `open` takes; a `BODY_RETRY` more for each `open` that fails.
- **No answer** (it is down, or does not say within 5 s): the session may be there yet, so it is
  kept and what the organ takes still goes to it; the organ's view says `answers: false`
  until it answers.
- **What is lost**: what came to the organ since the sense went, and the end of what it was
  hearing or seeing: a `start-of-input` of the old session may get no `recognition-complete`,
  nor the session a `session-closed`. Such an input holds the mouth back no more (§2.3). Told
  in words, a phrase begun meanwhile is not heard (§2.7).
- For those seconds the sound a body takes goes to the port its old session had, which the sense may
  already have given to another body's new one.
- A session with no ready input in its `open`'s answer cannot be asked after, and is not. A
  `404` that does not say `unknown_session` is not the sense's, and means nothing.

| Sense | `ce_type`s its contract names today |
|---|---|
| hearing | `speechrecog.start-of-input`, `speechrecog.recognition-complete`, `speechrecog.session-closed`; `dtmfrecog.*`, `tonerecog.*`, `levelrecog.*`, `soundrecog.*` (`start-of-input`, `recognition-complete`); `qualityrecog.recognition-complete`, `voicerecog.recognition-complete` |
| sight | `sightrecog.start-of-input`, `sightrecog.recognition-complete`, `sightrecog.session-closed` |
| proprioception | `propriorecog.current-state`, `propriorecog.recognition-complete`, `propriorecog.session-closed` |

**Proprioception** has no organ: the body itself posts to its `proprioception_in` how it is
(its CONTRACT §2), whole, when a session opens and each time that changes; with it, what
changed by no act of the body's own. What the sense could not take is told again every
`BODY_RETRY`.

The body reads nothing in `data`: what a sense recognised is the sense's to say and the
head's to understand. Two exceptions. Of a `*.current-state`, which says what is so now until
the next one of its session, the `text` and `started_at` are kept for `body://now` (§2.3). And on a body with `barge_in` (§2.3): the `source` and
`request_id` of a `speechrecog.start-of-input` of its hearing session, and the `request_id`
of a `speechrecog.recognition-complete` — who began to speak and when they finished, not
what was said.

### 2.2 Out: the body's stream

`BODY_STREAM` (default `body_<name>_events`), the envelope of
[`contracts/events.md`](../contracts/events.md), `ce_subject` = `BODY_ID` on every entry.
It is capped: every entry the body writes — percepts, acts, its life — trims it to about
`BODY_STREAM_MAXLEN` entries (Redis `XADD … MAXLEN ~`: approximately, whole nodes at a
time, so a little above it), oldest first. The default `10000` holds a five-minute call
whole, every level and quality report included; `0` caps nothing. It is the latest of a
body's perception, not an archive: whoever needs all of it reads it as it comes.

**Percepts**, republished: `ce_id`, `ce_type`, `ce_time`, `ce_traceparent` and `data`
exactly as the sense wrote them — perception times and transport time unchanged —;
`ce_source` = `/bodies/<name>/<sense>`, so a consumer that names a channel by the source's
last segment (the brain) sees `hearing`, `sight` and `proprioception`.

**Acts**: two events per tool call that ran (§2.3), `ce_source` `/bodies/<name>`,
`ce_traceparent` the call's, when it came with one:

- `body.act-start` when it begins — its turn come (one act at a time), before it is done:
  `{"act_id", "tool", "args", "thing" (through a held thing, §2.8), "started_at"}`;
- `body.act-complete` when it ended: the same `act_id`, `tool`, `args`, `thing` and
  `started_at`, and what came of it.

`act_id` is a uuid the body makes for the call, so a listener pairs the two; between them
the body is doing that act — for `speak_aloud`, its mouth is saying the phrase. A call
refused before it runs (an unknown tool, arguments the tool refuses: `bad_argument`) gets
neither. A start is told at most once and always before its completion; it is not
withdrawn.

```json
{"act_id": "6a0c4f6e-…", "tool": "speak_aloud", "args": {"text": "hello, who is there?"},
 "started_at": "2026-11-27T10:15:02.310Z"}
```

```json
{"act_id": "6a0c4f6e-…", "tool": "speak_aloud", "args": {"text": "hello, who is there?"},
 "result": {"spoken": "hello, who is there?", "completion_cause": "normal", "listeners": 1},
 "is_error": false, "started_at": "2026-11-27T10:15:02.310Z", "ended_at": "2026-11-27T10:15:04.020Z"}
```

A failed act: `is_error: true`, `result: null`, `error` the tool error's text.

A call through a held thing (§2.8) is an act too: `thing` its id beside `tool`, the thing's
own tool name; `args` as the head sent them; `result` the thing's structured content, or
`{"content": [...]}` its content when it gave none; the thing's own tool error is a failed
act, `error` its text.

```json
{"act_id": "…", "thing": "phone", "tool": "dial", "args": {"number": "112"}, "result": {"calling": "112"},
 "is_error": false, "started_at": "…", "ended_at": "…"}
```

**Its life**, `ce_source` `/bodies/<name>`, so that whoever plays space follows a body
from its stream alone:

| `ce_type` | When | `data` |
|---|---|---|
| `body.made` | the host made it (§2.6): new, or anew from another spec — its organs new, the mouth paired with nobody, their addresses possibly the same as before | `{"body": <as GET /bodies/<name>, §2.4>, "anew": bool}` |
| `body.sense-attached` | a sense's session got behind an organ: from now on what the organ takes reaches the sense, its ready bus answers. The first comes right after `body.made`, before any input: a spec's `hearing` arguments open the first hearing session inside the `PUT` (§2.6). A session opened again is a new one, with a new id | `{"organ": "ear", "sense": "hearing", "session_id": "…"}`: the session's id, as the sense's own events carry it |
| `body.sense-detached` | that session closed by itself, or was found gone (§2.1), while the body lives; the organ passes nothing on until the next `body.sense-attached` | the same, the session that closed |
| `body.let-go` | `DELETE /bodies/<name>` let it go | `{}` |

A body made anew says nothing of the old one's going but its new `body.made`; a host that
stops says nothing (it keeps nothing, §2.6): its bodies are made again by being PUT again,
each with its `body.made`.

### 2.3 In: the head's MCP

Streamable HTTP, stateless, JSON responses, on `/mcp`. Tool errors are MCP tool errors
whose text starts with a code (`bad_argument`, `speaking`, `timeout`). One act runs at a
time: a second call waits for the first (one body, one mouth). A call's `_meta.traceparent`
is passed on to speaking and onto the act's event.

**Which acts it has** (`tools`): of all it could have — its own below and its held things'
(§2.8) — the ones its application leaves it. `{"allow": [...], "deny": [...]}`:

- `allow`: only these; absent, all; `[]`, none. `deny`: not these; it wins over `allow`.
- Names as the head sees them, `speak_aloud` or `phone__dial`; `*` stands for any run of
  characters, so `phone__*` is all of a thing's tools, whenever it is held. A
  name nothing has now is no error; one no tool could have (not 1–64 of `[a-zA-Z0-9_-]`
  and `*`) is refused.
- An act left out is not in `tools/list`, and called all the same is answered as a tool the
  body does not know (JSON-RPC error `-32602`, `unknown tool "…"`): not done, not recorded.
- Said in the spec (§2.6) for a body when it is made, and by
  **`PUT /bodies/{name}/tools`** while it lives: the filter replaced whole (`{}`: all), `200`
  with it; not such a filter: `400`, the one before stays; no such body: `404`.
  `GET /bodies/{name}/tools` tells the one in force. Its sessions, organs and hands are not
  touched. The next list and the next call are under it; an act already taken is done, and
  a phrase that grows (below), once begun, is finished.
- It is about acts only: what the body perceives, a held thing's screen too, is the same.

A head that lists before each thought offers its model the new list at the next one. Tools
stand at the head of a model's prompt, so a changed list likely costs that request its
prompt cache.

**`speak_aloud(text)`** → `{spoken, completion_cause?, completion_reason?, listeners}` — only on a body with a
mouth (a voice). The body says it through its mouth (§2.7):

1. Nobody paired with the mouth, or the mouth closed: nothing is said, nothing opened —
   `{spoken: "", listeners: 0}`, not an error.
2. One speaking session per body, aimed at the mouth: `open {to: <mouth>, voice_name}`
   once, kept; a session speaking closed on its own (`speechsynth.session-closed` on its
   stream, or `speak` answering `unknown_session`) is opened again, once per phrase.
3. `speak {session_id, text}`, then wait for its `speechsynth.speak-complete`
   (`speech_events`, the same group; `request_id`, `spoken`, `completion_cause` read) — at
   most `BODY_SPEAK_TIMEOUT`.

`spoken` and `completion_cause` are speaking's for that phrase (`normal`: all of it;
`barge-in`: cut, `spoken` the part that went out; `cancelled`: stopped by its caller, below);
`listeners` how many targets the mouth had when it was said.

**Cancelled**: a `speak_aloud` its caller cancels (MCP's cancellation — on the
2026-07-28 protocol, which the official SDKs speak, the caller closing the call's request,
as the brain's `interrupt` does) is not left playing. Once its phrase is asked for, opening
and `speak` are not cut short by the cancel (they are bounded by `BODY_SPEAK_TIMEOUT`
instead), so the body knows the phrase's session; it then calls speaking's
`stop {session_id}` on it, waits — bounded as for any phrase — for the phrase's
`speak-complete` (`cancelled`, `spoken` so far), and answers that, not an error:
`{spoken, completion_cause: "cancelled", listeners}`. Whatever the cancelled caller no
longer reads, the act on the stream (§2.2) says what was said. A call cancelled before its
turn came (it waited for another act) says nothing and answers `cancelled`, `spoken` empty.
A phrase nobody cancels plays out as before. Any other tool's call, cancelled, ends as its
handler does: a held thing's call is cancelled towards the thing. An older client's
`notifications/cancelled` lands on no session of a stateless server and stops nothing.

**Barge-in**, on a body whose spec has `barge_in` (§2.6) — MRCP's reflex (RFC 6787 §8.8:
BARGE-IN-OCCURRED on the recogniser's START-OF-INPUT). While `speak_aloud` waits for its
phrase (from `speak`'s answer to the phrase's `speak-complete`), a
`speechrecog.start-of-input` of the body's hearing session whose `source` is not its own
mouth's — its SSRC (§2.7, as hearing names a source: 8 lowercase hex digits) or a name the
mouth is paired as (`as`, §2.7) — makes the body call
speaking's `barge_in_occurred {session_id}` on the phrase's session, once per phrase
(counted, `barge_ins`). Speaking cuts the phrase and reports its `speak-complete`
(`barge-in`, `spoken` so far), which `speak_aloud` answers and its act carries, as for any
phrase. So its own voice coming back on the line does not cut it; anyone else's does,
words that came on the ear's ready bus included (their `source` is a SenML name). How
long someone must speak before it counts is hearing's `onset_ms`, given in the spec's
`hearing`. A body without `barge_in` talks on, as before; whether a phrase may refuse
to be cut (speaking's `kill_on_barge_in: false`) is not offered.

**Not over another**, on the same body: a phrase does not begin while someone else is
speaking (UNIT-231; in MRCP terms, the recogniser was in speech before SPEAK). The body
keeps every input another opened on its ear — a `speechrecog.start-of-input` of its hearing
session whose `source` is not its mouth's — open until the `recognition-complete` with the
same `request_id`, or its hearing session closes or is found gone, or its ear is closed, or 130 s (or `BODY_SPEAK_TIMEOUT` and 10 s, if longer) pass with no completion
(hearing always reports one, by its `HEARING_MAX_UTTERANCE`, or `HEARING_WORDS_TIMEOUT` for one
begun in words; the bound is only against one lost). A
`speak_aloud` called while one is open says nothing: nothing reaches speaking, the far end
hears nothing, and it answers at once as a phrase cut before it played —
`{spoken: "", completion_cause: "barge-in", listeners}` — which its act carries (counted,
`barge_ins`). After that input's `recognition-complete`, a phrase plays as before. An input
that opens between the look and `speak`'s answer cuts the phrase as one during it does.
That is a body with no `pause_wait`; one with it waits first:

**Waiting for a pause** (UNIT-295), on a body with `barge_in` and a `pause_wait` over `0`
(§2.6, §5). A head cannot know that somebody is speaking: words come to it when they are over.
So the body waits, as a person at a table does, and nothing is asked of the head.

- **The wait.** Called while an input is open, `speak_aloud` waits until none is, and then for
  a pause: 0.3 s and a random part of up to 1 s more, with nobody beginning. Somebody begins:
  it waits for them too, and for a new pause. Then the phrase is said, whole, to whoever
  is paired with the mouth by then (nobody: step 1). With nobody speaking when it is called,
  it begins at once, as before.
- **The bound** is `pause_wait` from when the act's turn came, for all of it, however many
  spoke meanwhile. At the bound with nobody speaking the phrase begins, its pause cut short.
- **Two waiting for one pause.** The random part sets them apart: the first to begin is heard by
  the other, which waits on. The body looks once more right before it begins. Two that
  begin too close to hear each other are both cut; a phrase cut with **nothing of it
  spoken** (`barge-in`, `spoken` empty) is not over: it waits again within the same bound, the
  random part twice as long each time, up to 4 s. So they part, and
  past the bound none begins again.
  Who listens may hear such a start as an input that ended with no words. A voice slow
  to be made parts them worse: a phrase is heard only once it sounds.
- **A phrase already sounding is cut as ever**, once a word of it went out: it is answered
  `barge-in` with what was spoken and not said again. That is the head's to decide.
- **No pause in time**: nothing is said, and the answer is not an error but the shape it had, with
  the reason in plain words (MRCP's Completion-Reason, RFC 6787 §8.4.5, beside its cause):

  ```json
  {"spoken": "", "completion_cause": "barge-in", "listeners": 2,
   "completion_reason": "not said, nobody heard it: urn:body:pasha was speaking, and no pause came in 20s"}
  ```

  Who was speaking is the input's `source` as the ear names it, its closing separator left off;
  one that is only a number on the line (an SSRC) is `somebody`. Counted once in `barge_ins`;
  each start cut before a word is one more.
- **Cancelled** while it waits (its caller cancels or goes away, as above; a `stop` of a phrase
  that grows): it ends at once, `cancelled`, `spoken` empty, nothing said. A body let go or made
  anew ends its wait the same way. A caller on an older protocol that goes away cancels nothing,
  as ever: its phrase waits on and is said.
- **A speaker who leaves** ends its input like anyone: a mouth taken from the ear, or a body let go,
  sends its end (§2.7), and sound that stops is ended by hearing. If no end comes at all, the wait
  ends at its bound, and the input is forgotten as above (130 s); the ear closed or its
  session gone frees the wait at once.
- **What is heard while waiting does not stop the phrase.** Somebody was speaking, so something
  is always heard: to stop for it would be to lose the phrase again, and to ask a weak model to notice
  that and say it anew. The bound keeps a phrase from being old when it is said. What was
  heard is on the stream before the act's end, and a brain tells it as heard while it was
  saying this; a head that would rather take its words back cancels.
- **Acts wait behind it**, as behind any phrase: the act has its turn, its `body.act-start` is
  told when the wait begins, and one asked after it (`go`, `look_around`) is done after it, so
  nobody says goodbye from the next room. Each phrase's wait is its own, from its own turn.
- **Whoever calls** waits so much longer: keep `pause_wait` + `BODY_SPEAK_TIMEOUT` under the
  caller's own bound (the brain's `BRAIN_ACT_TIMEOUT`, `90s`), or it gives up on a phrase
  about to be said (which cancels it). `20s` with the default `60s` fits, and is two or three
  phrases of somebody else's.
- **One who speaks on and on** keeps the floor: a phrase called right after one's own, with nobody
  speaking, begins at once, before the pause of those who wait. They wait for that one too, to their bound.

Open, with UNIT-226: on a phone our own voice comes back under the line's SSRC, not the
mouth's, so the echo of the tail of our previous phrase opens an input like anyone's and
holds the next phrase back until its `recognition-complete` (hearing's merge window after
the echo ends) — the same false barge-in UNIT-226 is about for a phrase cut. Whatever
window UNIT-226 settles (an onset within N ms of our own phrase is not another's) will
apply here too: an onset inside it will not hold the next phrase back. Until then, none is
excused.

Speaking failing is `speaking: …`; no phrase reported in time is `timeout: …`.

**Speaking gone in the middle of a phrase** (killed, restarted) reports its end no more. So from
`speak`'s answer to the `speak-complete` the body asks it every `BODY_SENSE_CHECK`: an `append` to
the session with an empty `request_id`, which changes nothing. Speaking that has the session
refuses it as `not_open`; one that has not says `unknown_session`. It answers at once whatever it is
synthesising, so a slow voice is not taken for a dead one: how long the phrase takes is bounded by
`BODY_SPEAK_TIMEOUT` alone.

- **The session is gone** (`unknown_session`, to the question, an `append` or a `stop`): the phrase
  has 1 s more for a `speak-complete` already on its way, then the act ends:
  `is_error`, `speaking: gone in the middle of the phrase (it no longer has the session); known to
  have been spoken: "…"`. So within `BODY_SENSE_CHECK` and 1 s of speaking answering again.
- **No answer** three times running is the same, `(it does not answer)`: at most 16 s after it
  went at the default, 21 s when each question waits out its 5 s. Fewer is nothing.
- **Known to have been spoken**: the sentences all of whose sound went out, by speaking's
  `speech-marker`s (its `text`): each but the last begun. Of that last one nobody knows how
  much, and it is not told; a phrase of one sentence has nothing known, `""`.
- The body does not say the phrase again: that is the head's to decide. The next act runs as
  any; its phrase finds the session gone and opens another (step 2).

Text with nothing a voice says — no letter or digit: `"?"`, `"..."`, `""` — is not said.
Speaking refuses it (its `nothing_to_say`, speaking's §2.2), and the body passes that on as
the act's own error, as it is: `nothing_to_say: nothing to say aloud`, `is_error`, no
`listeners` reported as reached. The body does not judge text itself; with nobody paired
(step 1) nothing reaches speaking, and the answer is `listeners: 0` as for any text.

What speaking reports is what it *sent*, not what anyone heard: whether a listener heard
it is that listener's own perception, on its own stream.

**A phrase that grows** (UNIT-242) — for a head that streams its model's answer and hands
the words on as they are written. The tool and its `inputSchema` stay as they are (the
schema is what a model sees, and it would fill fields of this kind); the phrase rides in
the call's `_meta`, beside `traceparent`:

```json
{"name": "speak_aloud", "arguments": {"text": "Добрый д"},
 "_meta": {"phrase": {"id": "<the caller's id>", "more": true}}}
```

- **Opened** by the first call with an id not seen: the phrase is one act. It waits for the
  body's one-act turn as any act does, then goes as above — nobody paired, not over
  another, or waiting for a pause, the session — and is opened at speaking (`speak` with `more`) once its text has
  a letter or digit (speaking refuses a phrase with none). Its calls do not wait for the
  turn: what they bring is kept until speaking has the phrase, and handed on then.
- **Fed** by calls with the same id and `"more": true`: their text is handed on by
  speaking's `append` as it comes (any text, half a word too — speaking cuts sentences).
  Each is answered **at once**: `{"open": true, …}` while the phrase still takes text, or
  — the phrase already over: cut by a barge-in, cancelled, not said (nobody paired,
  someone else speaking) — its answer as below, so the head stops feeding. Text brought to
  a phrase that is over is not said.
- **Closed** by the call with the id and no `more`: its text is the last; it is answered,
  as `speak_aloud` is, once the phrase is spoken — `{spoken, completion_cause?, listeners}`
  for the whole phrase. A call of the phrase after that gets that answer again (for a
  minute) and says nothing.
- **Stopped** by a cancelled call of it (the closing one, or a piece cancelled as it
  came), or by a call whose `_meta.phrase` has `"stop": true` — for a head with no call of
  the phrase in flight: as a cancelled `speak_aloud`, speaking's `stop`, answered
  `cancelled`, `spoken` so far.
- **Left open**: a phrase with no piece for `BODY_PHRASE_IDLE` is closed by the body, as
  if its last piece had come, and what came of it is said.
- **One act on the stream**: its `body.act-start` when its turn comes, `args.text` the text
  so far; its `body.act-complete` with `args.text` all of the text brought.
- Barge-in and not-over-another hold for the phrase's whole life, as for one call. While it waits
  for a pause its pieces are taken, answered `open`, and said together once it begins;
  `BODY_PHRASE_IDLE` counts from there.
- A call with the id unseen and no `more` is an ordinary `speak_aloud`.
- When `speak_aloud` grows arguments beyond `text` (a voice, …), `text` stays last in its
  `inputSchema`: a model writes arguments in the schema's order, and a streamed `text`
  must have the rest before it starts. A phrase's arguments other than `text` are its
  first call's.

**`look_around(organs?)`** → `{asked: [...]}` — only on a body with an ear or an eye.
Takes in anew what is around, through the perceiving organs named (`ear`, `eye`; none
named: every one the body has), each once, in that order. It answers at once with the
organs asked, and its act (`args.organs` the organs asked) is all it does: the body does not
know what is around it. Whoever plays space reads the act on the body's stream and sends
what is there to those organs again, as on coming in; it comes back as percepts, on their
own time. With nobody playing space, nothing comes. A mouth (it perceives nothing), an
organ the body has not, or no organ at all is `bad_argument`. A closed organ is asked all
the same; what space sends to it is dropped there (§2.7).

**`pick_up(thing)`**, **`drop(thing)`** → `{thing}`; **`give(thing, to)`** → `{thing, to}` —
on a body whose host has a `SPACE_URL`. Answered once it is so: the body says whether it has
room or holds the thing, then asks space to move it (§2.8). `thing` is a thing's id (§2.8),
`to` a body's name; anything else is `bad_argument`. Not done, the act is an error whose text
is the reason in words for a model:

- the body's: `Your hands are full: you hold <thing>, <thing>.`, `You hold the <thing> already.`,
  `You hold no <thing>.`;
- space's, as it says it: that the thing is not to be had, that nobody of that name is here,
  that the other's hands are full (space CONTRACT §6.2);
- `space: …`, when space did not answer. Whether the thing moved is then not known; space tells
  the body what it holds (§2.8).

**`go(exit)`** → `{exit}` — on every body. To go through an exit of the place the body is in,
to the place it leads to, with what it holds. A recorded act answered at once, as `look_around`
is: the body does not know what exits are around it, nor where it is. Whoever plays space
reads the act and answers it in the world: the head perceives the place come to, or, from
the place it is still in, why it did not go. `exit` is the exit's name, as space tells it (the
last part of `urn:space:<place>:<exit>:`), of the same letters as a thing's id; anything else
is `bad_argument`.

**`skip_turn()`** → `{skipped: true}`. Does nothing, on purpose: the head waits for the
next batch of perception. Answers at once.

**A held thing's tools**, `<thing>__<tool>` (§2.8): passed to the thing (with the call's
`_meta.traceparent`), answered with its answer as it gave it. An act like any: one at a
time with the body's own.

**Resource `body://self`** — `application/json`, the same as `GET /body`.

**Resource `body://now`** — `application/json`: what the body's senses say is so now, each in
words, `[{"channel": "proprioception", "text": "In your hands now: coffee-1 (a cup of black
coffee).", "since": "…"}]`. For a head to have before it at each thought and not to remember.
A sense with nothing to say is not in it. After a change of the body's own the reading waits
up to half a second for the sense to word it, and then leaves the sense out: what is read is
never older than that change.

### 2.4 `GET /bodies/<name>` (and `GET /body`)

```json
{"id": "0f6b…", "name": "a", "appearance": [{"type": "text", "text": "a tall woman in a grey coat"}],
 "ears": [{"audio_in": "body:46000", "hearing_in": "http://body:8080/bodies/a/ear/in", "open": true, "sense": true, "session": "hs-7f…"}],
 "eyes": [{"video_in": "body:46002", "sight_in": "http://body:8080/bodies/a/eye/in", "open": true, "sense": true, "session": "sg-2c…"}],
 "mouth": {"open": true, "targets": {"b": "body:46004"}},
 "held": [{"id": "phone", "description": "a black phone", "mcp": "http://phone:8080/mcp", "answers": true, "tools": ["phone__dial"],
           "counts": {"connects": 1, "lost": 0, "tools_left_out": 0, "updates": 3, "posted": 3, "dropped": 0, "errors": 0}}]}
```

The body as an observer perceives it (`appearance`, absent when it has none) and its organs: where each takes input (§2.7),
whether it is open, whether a sense session is behind it now (`sense`) and which (`session`,
its id; absent while there is none), and whom the
mouth is paired with (`targets`; `words`, §2.7, absent while nobody is told in words), who taps its ear and its eye (`taps`, §2.7; absent while nobody does); and what it holds (§2.8): `held`, by id — never a thing's headers —, `[]` for nothing, `null` when nobody has told it. A thing with no MCP has no `mcp`, tools or counts. An organ is there from the body's making, with a sense or without;
`ears` and `eyes` are empty only for a body without that sense. The ready buses' URLs are
given with `BODY_URL`, absent when it is empty. The env's body answers at `GET /body`
too, as a body run alone always did.

### 2.5 `GET /bodies/<name>/events`

The body's stream (§2.2) as [server-sent events](https://html.spec.whatwg.org/multipage/server-sent-events.html),
for a head that is not on the inside network: with this and `/mcp` a head needs only the
body's URL. `<name>` is a body on this host; any other name is `404`.

- **Where it starts.** After the entry `Last-Event-ID` names (a reconnect), else after
  `?from=<id>` (`from=0`: the whole stream), else from now — after the entry that was
  last when the request came. An id that is not a stream entry id is `400`.
- **One entry, one event.** `id:` the Redis entry id, `data:` the entry as a CloudEvent in
  its JSON format: each `ce_` field without the prefix, `data` as JSON (as a string when it
  is not JSON). No `event:` line: an `EventSource` gets each in `onmessage`.

```
id: 1764238502310-0
data: {"specversion":"1.0","id":"7f1c…","source":"/bodies/b/hearing","type":"speechrecog.recognition-complete","subject":"0f6b…","time":"2026-11-27T10:15:04.120Z","datacontenttype":"application/json","traceparent":"00-…","data":{"text":"Hello, who is there?",…}}
```

- A comment line (`: keep-alive`) when nothing came for 15 s; the stream ends only when
  the head goes or Redis fails (counted in `errors`; the head reconnects with its last id).
- Each watcher holds one blocking read on Redis; there is no fan-out of its own.

`GET /health`: `{"status": "ok", "version", "bodies": {"<name>": counts}, "foreign",
"errors"}` — a body's counts: `relayed`, `unlisted` (§2.1), `opened`, `open_errors`, `lost` (§2.1: sense
sessions found gone), `acts`,
`act_errors`, `errors`, `barge_ins` (§2.3: phrases cut, or not begun over another), its `organs` (§2.7) and `held` (§2.8); `foreign` and `errors` at the
top are the host's reader's. For the
env's body also `self` and its `counts` (with the host's `foreign` and `errors` in them), as
a body run alone always answered.

### 2.6 The host: `/bodies`

One process carries many bodies. Declarative: the application says what a body is and the
host makes it so; the host keeps nothing — after a restart it carries only what is declared
again (a body's stream stays in Redis). The units a body is made of are the host's
(`HEARING_MCP_URL`, `SIGHT_MCP_URL`, `PROPRIOCEPTION_MCP_URL`, `SPEAKING_MCP_URL`); a spec names which it has.

**`PUT /bodies/{name}`** — a spec, JSON, unknown fields refused. `{name}`: lower-case
letters, digits, `_`, `-`; it names the stream `body_<name>_events` and the source.

```json
{"id": "0f6b…", "senses": ["hearing", "sight"], "voice": "piper_ljspeech", "language": "en",
 "hearing": {"recognize": ["speech", "dtmf", "tones"], "tones_plan": "eu", "onset_ms": 300},
 "appearance": [{"type": "text", "text": "a tall woman in a grey coat"},
                {"type": "image_url", "image_url": {"url": "data:image/jpeg;base64,/9j/4AAQ…"}}]}
```

| Field | Meaning | Absent |
|---|---|---|
| `id` | the subject's uuid | derived: uuid v5 (URL namespace) of `urn:units:body:<name>` |
| `appearance` | what an observer perceives of it: OpenAI content parts, a JSON array of objects each with a `type`; carried as given, nothing in a part read but its type | none |
| `description` | appearance's older name, read for one release (UNIT-155) as `[{"type": "text", "text": description}]`; with `appearance` too, `bad_spec`; never answered — the spec comes back with `appearance` | — |
| `senses` | `hearing`, `sight`, `proprioception`: each a session opened on the host's sense; one the host has not is refused | none |
| `voice` | speaking's `voice_name`: a body with a voice has a mouth and `speak_aloud`; refused when the host has no speaking | no mouth |
| `language` | the senses' session language, ISO 639-1 | they guess |
| `barge_in` | `true`: a phrase is cut when its ear hears another begin to speak, and not begun while another is speaking (§2.3); needs `voice` and `hearing`, else refused | `false`: it talks on |
| `pause_wait` | with `barge_in`: how long a phrase called while another is speaking waits for a pause (§2.3), a Go duration, `"20s"`; `"0s"`: not at all; over 0 without `barge_in`, or no duration, is refused | the host's `BODY_PAUSE_WAIT` |
| `hearing` | the rest of hearing's `open` arguments (its CONTRACT §2.1: `recognize`, `tones_plan`, `onset_ms`, `merge_window_ms`, `stt_model`, …), a JSON object passed as given, unread, on every `open` (§2.1); its `speech_language` before `language`. `idle_timeout_ms` is the body's own (`0`) and refused here; `hearing` on a body without hearing is refused; what hearing refuses is `bad_spec: hearing: <hearing's error>` | `{}`: speech only, as hearing's default |
| `tools` | which acts it has when it is made: `{"allow": [...], "deny": [...]}` (§2.3), e.g. `{"deny": ["go", "look_around"]}` where nobody plays space | all it could have |

`201` with the body when it is new. The same spec again: `200`, nothing changes, a `tools` set since through its own door (§2.3)
included. Another
spec: the body is let go and made anew, `200` — its sessions closed and opened again, its
organs too (new addresses, the mouth paired with nobody), its stream the same. A spec refused: `400`, `bad_spec: …`;
a body already there under that name is left as it was.

The answer, and each item of `GET /bodies` (by name):

```json
{"name": "a", "id": "0f6b…", "spec": {…},
 "body": "/bodies/a", "mcp": "/bodies/a/mcp", "events": "/bodies/a/events", "organs": "/bodies/a/organs"}
```

Its addresses are relative to the host. Under them: its self (§2.4), its MCP (§2.3, the
same tools and resource), its stream (§2.5).

**`DELETE /bodies/{name}`** — lets it go: its senses' sessions, its speaking session and its
organs closed; `204`,
or `404`. What it leaves is its stream, ending with `body.let-go`: readable for
`BODY_STREAM_RETENTION` (default `24h`) — a judge or a replay reads a body after its end —,
then gone (Redis `PEXPIRE`, set when it was let go). `0` keeps it for ever, as before.
A body made under that name again (`PUT`) before then takes its stream back, all of it,
and keeps it (`PERSIST`). A host that stops lets nothing go: its bodies' streams keep no
expiry, and are theirs again when they are PUT again.

The env's body (`BODY_NAME`) is made by the same `PUT` at start, its MCP also at `/mcp`.

### 2.7 Organs

Each organ is a place of its own: UDP ports from the host's `BODY_ORGAN_PORT_MIN..MAX`, given
out as `BODY_ORGAN_HOST:<port>` — the ear one, the eye a pair (an even port for RTP, the one
above for RTCP), the mouth one. They are bound when the body is made and given back when it
is let go; a host with no ports left refuses the body (`503`).

**The ear and the eye relay.** What arrives on an organ's port goes on, byte for byte, to
the same port of its sense's session input (`audio_in`; `video_in` and the one above) from
the organ's own port: an RTP source keeps its SSRC, so hearing still tells sources apart.
Their **ready bus** — `POST /bodies/{name}/ear/in`, `/eye/in`, a SenML pack — is passed as it
came, with its `Content-Type`, to the session's `hearing_in` or `sight_in`, and the sense's
answer is the answer, but for one: a session the sense no longer has is no session
(§2.1). What an organ cannot pass on is dropped and counted: closed
(`dropped_closed`; on the ready bus `409 closed`), no session behind it (`dropped_no_sense`;
`503 no_sense`).

**Tapping the ear and the eye.** Besides the sense behind it, an organ gives a copy of what it
takes to every device attached to it, so that somebody hears and sees what the body does, as it
comes: `PUT /bodies/{name}/ear/taps/{id}` (`/eye/taps/{id}`)
`{"to": "host:port"?, "in": "<http(s) URL>"?}` → `201` (`200` when that id is moved, or already
there as it is), the organ's view. An organ takes two things, and a tap names where it wants
each; one of the two at least:

| | Of the ear | Of the eye |
|---|---|---|
| `to` | the sound: every RTP packet, one UDP datagram each, to that port | the picture stream: RTP to that port, its RTCP to the port above |
| `in` | the words of its ready bus: each SenML pack `POST`ed there, with its `Content-Type` | the same of its own: descriptions, single frames, what a held thing shows |

- **As it came.** Nothing is decoded, mixed or renamed: several voices stay several SSRCs,
  each with its name in its header extension when it has one (`as`), a pack is the body
  that was posted. Packets keep the order they came in, and so do packs; between the two there
  is no order. They leave from a port of the tap's own, not the organ's.
- **What the character takes.** A closed organ gives a tap nothing. An open one does whether
  or not a sense is behind it just then, and whatever the sense answers to a pack: a sense
  opened again loses its taps nothing. What an organ took before the tap came is not sent.
- **It only listens.** Each tap has its own queue (1024 packets, 8 packs) and its own senders;
  the sense waits for none of them. A tap that is slow, gone or refuses loses what it does not
  take: full, dropped (`dropped`); not sent, or answered with anything but `2xx` or not within
  5 s, an error (`errors`); never tried again. `sent` is what went out; over UDP that is not
  that it arrived.
- **It is the body's**, whoever plays it, and it stays while the senses' sessions come and
  go. A body made anew has none, and `body.made` says so, as of the mouth's targets; with a body
  let go they end. A `to` is resolved once, by the `PUT`.
- `{id}` as a body's name. Refused with `400`: neither `to` nor `in`, a `to` that is no
  `host:port` or does not resolve, an `in` that is no `http(s)` URL, the organ itself. An organ
  the body has not is `404`. `DELETE …/taps/{id}` → `204`, or `404`.
- Told under `taps` in `GET /bodies/{name}`, `GET /body` and `…/organs`: by id, `to`, `in` as
  given, `counts`. Each change is recorded: `body.organ-tapped` / `body.organ-untapped`, `data`
  `{"organ": "ear", "tap": id, "to", "in"}`, so a body's stream says who listened, and when.

**Who may attach** is not the body's to know: whoever reaches this API may, as with everything
in it, and the caller checks it. Whoever plays space need not know of taps: pairing leaves them
alone. One that gives an ear the sound only while it is tapped reads them here (space CONTRACT §4.2). A chain of taps that comes back to its own organ goes round for ever; not making one is
the caller's.

**The mouth sends.** Speaking's session sends into the mouth's port; the mouth sends each
packet on to every target paired with it, under its own SSRC — from the body's id, the
same on every start — with sequence and timestamp going on across speaking's sessions (a
new incoming SSRC continues at the next sequence number, the timestamp moved by the wall
time since the last packet, at 48 kHz). So the body's voice is one source to whoever
hears it, and a device line that keeps its first SSRC does not lose it. Not RTP (no
version 2, under 12 bytes): dropped (`dropped_bad`). No targets: `dropped_no_target`.

**Open and closed.** `PUT /bodies/{name}/ear` (`/eye`, `/mouth`) `{"open": bool}` → `200` the
organ as `GET …/organs` tells it; an organ the body has not is `404`. A change is recorded
on the body's stream: `body.organ-opened` / `body.organ-closed`, `data` `{"organ": "ear"}`.
A closed mouth sends nothing, and `speak_aloud` says nothing through it.

**Pairing the mouth** is done by whoever plays space — who hears whom is not the body's
to know: `PUT /bodies/{name}/mouth/targets/{id}` `{"to": "host:port", "as": "urn:body:a:"?}` →
`201` (`200` when that id is moved, named otherwise, or already there), the mouth's view; `{id}` as a body's name; a `to` that is
no `host:port`, or does not resolve, is `400`. (`in`, for one told in words, is below.) `DELETE …/targets/{id}` → `204`, or `404`. Each
change is recorded: `body.organ-paired` / `body.organ-unpaired`, `data` `{"organ": "mouth",
"target": id, "to": "host:port"}`, and `as` when paired with one. A target is another body's ear, a device's downlink (a
web call's `audio_in`), anything that takes speaking's L16.

**`as`**, optional, is whom the mouth is to that target: a URN of a SenML name's characters
(RFC 8428 §4.5.1), at most 255, else `400`. The body reads nothing in it: whoever plays space
knows by what name this body is perceived. Every packet to that target carries it as its
CNAME in an RTP header extension (RFC 7941; the form in hearing CONTRACT §4.1), so the voice
is named from its first packet, and whoever listens needs telling nothing, nor again after a
restart. SSRC, sequence, timestamp and sound are as ever, and so are the packets to a target
with no `as`: a device line is paired without one.

**In words.** `{"in": "<URL>", "as": "urn:body:a:", "to": …?}` pairs the mouth with a ready bus:
another body's ear's (`hearing_in`), anything that takes the same SenML. With a `to` it gets the
sound as well, without one the words only. `in` is an `http(s)` URL and wants an `as` that
ends in a separator (`:`, `/`, `.`), since words have to be somebody's; else `400`. Of each phrase it
is sent two packs of one record, `POST`ed as `application/senml+json` (hearing CONTRACT §4.2):

| When | Record |
|---|---|
| the first of its sound goes out (speaking's first `speech-marker` of the phrase) — not when the act starts, which may be long before with a slow voice, or for nothing | `{"bn": as, "bt": now, "n": "start-of-input", "vs": "speech"}` |
| it is over (`speak-complete`, or speaking gone in the middle of it, §2.3) | `{"bn": as, "bt": now, "n": "speech", "vs": spoken}`: what was spoken, so of a phrase cut only what went out, and blank when that is not a word; with speaking gone, what is known to have been: its sentences before the one that was sounding, blank when that was the first |

- **Who was there when it began** is told the words. A target paired while a phrase plays
  hears of the next one; one that refused the beginning (a closed ear, `409`; no sense behind it,
  `503`) is not told that phrase's words. One taken away, or aimed elsewhere, while it plays is
  sent a blank end at once: it heard a voice, not what it said. So is everyone when the mouth is
  closed, or its body let go. The same `PUT` again changes nothing, in the middle of a phrase too.
- **The pace is the sound's.** The phrase is synthesised and played as ever, whoever listens;
  the body reckons no time of its own.
- **Nobody takes the sound.** With `BODY_SILENT_VOICE` set, a phrase begun while no target has a
  `to` is asked of speaking in that voice (`speak`'s `voice_name`), which is to answer silence as
  long as the words take (`engines/tts/silent`). All else is as with sound: the markers, the pace,
  the cut, `spoken`, the act. Settled once for a phrase, as it is opened at speaking: a target
  that takes the sound from the middle of a silent one gets silence, and the next phrase in the
  body's own voice; the last one gone, the phrase under way stays as it is. The body does not ask
  who listens behind a `to`: whoever plays space gives it where the sound is wanted. An engine
  behind that voice that fails, fails the phrase, as any does.
- Each target is told its phrases in order and waits for no other; the mouth waits for none.
  A record is sent once, with 5 s to be taken. What was taken counts as `words_out`, what was
  refused as `words_refused`, what got no answer in `errors`.
- **Not twice.** The body does not know what an ear does with sound. One told in words with
  its sound beside, so that its taps get it, is opened with nothing of speech to recognise
  (the spec's `hearing`: `{"recognize": []}`), or its mind hears every phrase twice.
- An ear closed in the middle of a phrase and still closed at its end hears no words of it;
  opened again by then, it hears them all.
- `targets` tells such a target as any other, its `to`, empty when it has none; `words` beside
  it, `{id: in}`. The pairing is recorded with its `in`, and with `to` when it has one.

`GET /bodies/{name}/organs` — each organ the body has, by kind: `address`, `open`, `sense`
and `session` (ear, eye: the id of the sense session behind it, absent while there is none),
`answers` (ear, eye: `false`, and there only then, while that sense does not answer, §2.1),
`targets` and `words` (mouth), `taps` (ear, eye), `counts` (`in`, `out`, `dropped_*`, `errors`; the mouth's
`words_out`, `words_refused`). The same is
in `GET /health` under each body's `organs`.

### 2.8 Hands: held things

A thing is not part of a body: it can be broken, lost, given to another, and it may be an MCP
server, a phone with tools and a screen. Where it is and on whom is space's, and who of two
has it. The body's is how much it holds: `BODY_HANDS` things, two unless said otherwise, and
what it does with them.

**What the body asks of space**, at `SPACE_URL` (space CONTRACT §6.2), one thing at a time:

| Act | Call | Done |
|---|---|---|
| `pick_up` | `POST /things/{id}/take` `{"by"}` | `200` `{"id", "description"?, "mcp"?, "headers"?}`: it is in the hands |
| `drop` | `POST /things/{id}/drop` `{"by"}` | `204`: it is not |
| `give` | `POST /things/{id}/give` `{"by", "to"}` | `204`: it is not |

`409` `{"error"}` is a refusal, given to the head as it is. `by` is the body's name.

**What space tells the body**, each answered `204`:

| Call | Meaning |
|---|---|
| `PUT /bodies/{name}/held/{thing}` `{"description"?, "mcp"?, "headers"?, "by"?}` | it holds this now. With `by` another gives it, and a body with no room refuses: `409`, `The hands of <name> are full.`; without, it is so, room or none. One held already is told anew |
| `DELETE /bodies/{name}/held/{thing}` | it holds it no more; `404` when it did not |
| `PUT /bodies/{name}/held` `{"things": [{"id", …}]}` | all it holds, `[]` for nothing: on coming into the world, on `body.made`, and when space finds it otherwise |
| `DELETE /bodies/{name}/held` | nobody says now what it holds: it left the world |

`{thing}` is 2–32 of `a-z0-9_-`, a letter first. `description` is what it looks like, in words.
`mcp` is an `http(s)` URL, absent for a cup, and for a phone that is broken; `headers` are sent
with every request to the thing (a bearer token), kept in memory only, never told, never
logged. Anything else is `400`; no such body, `404`. While a `pick_up` is being asked, its place
is kept: a gift that comes meanwhile does not take it.

- A body keeps nothing of this over its own remaking: until it is told, it holds nothing and
  does not know that it does, which is not the same as empty hands.
- The body tells its proprioception all it holds at each change (§2.1), and as something that
  happened only what came or went by a single `PUT` or `DELETE`: not its own acts, nor a whole
  telling, which is how things are.

**One MCP client per thing that has an MCP** (the official Go SDK, streamable HTTP), connected
on its own time: the `PUT`, and `pick_up`, answer before. Once it answers, its tools are on the body's `/mcp` as
`<thing>__<tool>` — the function names OpenAI and LiteLLM take, `[a-zA-Z0-9_-]{1,64}`, the
prefix included. A tool whose full name passes 64 characters or is no such name, or whose
input is no object, is left out (`tools_left_out`, of its last list). The body's tool list
changes when a thing comes, goes, falls silent or answers again, and when its own list
changes (its `notifications/tools/list_changed`, or seen when it is asked):
`notifications/tools/list_changed` goes out to whoever listens; a head lists before each
thought anyway. A thing is asked for its tools every `BODY_THING_CHECK`. One that does not
answer — or a call to it that fails below the tool — has its tools taken off at once
(`lost`, `answers: false`) and is asked again every `BODY_RETRY`; once it answers they are
back (`connects`). A call to it while it does not answer is `thing: <id> does not answer`.

**What it shows**, in plain MCP: the body subscribes to every resource the thing lists
(`resources/subscribe`, or the newer protocol's `subscriptions/listen`); on
`notifications/resources/updated` it reads the resource and posts each content to the
eye's ready bus (§2.7) as one SenML pack named for the thing, `bn` `urn:thing:<id>:` — the
same identity space uses for the thing lying in a location — `bt` when it was read, every
record `is_state: true` (sight CONTRACT §4.2): a resource read is what is there now:

| Content | Record |
|---|---|
| text, `text/*` or no `mimeType` | `{"n": "description", "vs": <text>}` |
| `image/jpeg`, `image/png` | `{"n": "frame", "vd": <base64url>}` |
| anything else — audio too: hearing's `hearing_in` takes words only | dropped, counted |

So it comes back as the body's own percept: sight's `recognition-complete` with `source`
`urn:thing:<id>:`. An eye closed or missing, or one with no sense behind it: dropped and
counted (`dropped`; the eye counts it as on its ready bus). A thing's counts: `connects`,
`lost`, `tools_left_out`, `updates`, `posted`, `dropped`, `errors` (subscribe, read).

## 3. The log

JSON lines on stdout: `sense: opened` (sense, session, address), `sense: its session
closed, opening again` / `its session is gone without a word, opening again` / `does not answer` / `answers again, its session kept`, `organ: opened` / `closed` / `paired` / `unpaired` / `tapped` / `untapped`, `mouth: speaking
aimed at it` / `waits for a pause` / `a pause` / `no pause in time` / `spoken` / `speaking is gone in the middle of a phrase` / `words not taken` / `words not sent`, `hands: holds` / `taken` / `told all they hold` / `nobody tells what they hold` / `a thing answers` / `stopped
answering` / `subscribed` / `dropped …` (never a thing's headers), `act` (thing, tool,
args, result, is_error, act_ms), and every failure with its `err`.

## 4. What it does not do

- think, or know there is a head: it waits to be told;
- read what its senses recognised, or the arguments it opens them with: it carries them
  (with `barge_in`, it reads who began to speak, §2.3);
- know devices or other bodies: its organs have addresses, and whoever plays space points
  sources at them and pairs its mouth; it asks space for a thing and does not know where
  one is;
- hear itself, unless space pairs its mouth with its own ear.

## 5. Config

| Variable | Meaning | Default |
|---|---|---|
| `REDIS_ADDR` | the streams | — (required) |
| `BODY_NAME` | a body made from the env at start, by this name: lower-case letters, digits, `_`, `-`; names its stream and source | — (no body from the env: only what is PUT) |
| `BODY_ID` | the subject's uuid | derived: uuid v5 (URL namespace) of `urn:units:body:<name>` |
| `BODY_APPEARANCE` / `BODY_APPEARANCE_FILE` | what an observer perceives of it: content parts, JSON inline or in a file — not both | none |
| `BODY_DESCRIPTION` / `BODY_DESCRIPTION_FILE` | the same in words, read for one release as one text part; text, or a file — not both, and not with an appearance | empty |
| `BODY_STREAM` | where it publishes | `body_<name>_events` |
| `BODY_GROUP` | the host's consumer group on the senses' and speaking's streams; one per running host | `body_<name>` with `BODY_NAME`, else `bodies` |
| `HEARING_MCP_URL` | hearing's MCP, for every body here | — (no ears) |
| `SIGHT_MCP_URL` | sight's MCP, for every body here | — (no eyes) |
| `PROPRIOCEPTION_MCP_URL` | proprioception's MCP, for every body here | — (they feel nothing of themselves) |
| `SPACE_URL` | space's API, where a body asks for things, for every body here | — (no `pick_up`, `drop`, `give`) |
| `BODY_HANDS` | how many things a body holds, by its own acts and by others' gifts; `0`: no bound | `2` |
| `SPEAKING_MCP_URL` | speaking's MCP, for every body here | — (no mouth, no `speak_aloud`) |
| `BODY_VOICE` | speaking's `voice_name` | — (required with a mouth) |
| `BODY_SILENT_VOICE` | speaking's `voice_name` for a phrase no target takes the sound of (§2.7), as `silent_any`, for every body here; `<engine>_<voice>`, else the start stops | — (every phrase in its body's own) |
| `BODY_LANGUAGE` | the senses' session language, ISO 639-1 | — (they guess) |
| `BODY_ORGAN_HOST` | the host the organs' addresses are given out with | `body` |
| `BODY_ORGAN_PORT_MIN`, `BODY_ORGAN_PORT_MAX` | the organs' UDP ports, for every body here (4 a body with all its organs) | `46000`, `46199` |
| `BODY_URL` | the base the organs' ready buses are given out with in `GET /body` | `http://body:<PORT>` |
| `BODY_SPEAK_TIMEOUT` | how long `speak_aloud` waits for its phrase, for every body here | `60s` |
| `BODY_PAUSE_WAIT` | how long a phrase called while another is speaking waits for a pause (§2.3), for every body here with `barge_in` whose spec has no `pause_wait`; a Go duration, `0`: it is not said, answered at once | `0` |
| `BODY_PHRASE_IDLE` | how long a phrase that grows waits for its next piece before the body closes it (§2.3) | `10s` |
| `BODY_RETRY` | the pause before a sense is asked to open again, and a held thing that does not answer | `2s` |
| `BODY_SENSE_CHECK` | how often a sense is asked whether it still has the body's session: how long a body may stay deaf or blind once a restarted sense is back (§2.1); and speaking, while it says a phrase (§2.3) | `5s` |
| `BODY_THING_CHECK` | how often a held thing is asked for its tools (§2.8) | `10s` |
| `BODY_STREAM_RETENTION` | how long a let-go body's stream stays (§2.6), a Go duration; `0`: for ever | `24h` |
| `BODY_STREAM_MAXLEN` | about how many entries each body's stream keeps, trimmed on every write (§2.2); `0`: no cap | `10000` |
| `PORT` | `/bodies`, each body's MCP, self and events, `/mcp` and `GET /body` for the env's, `GET /health` | `8080` |

`BODY_ID`, `BODY_APPEARANCE(_FILE)`, `BODY_DESCRIPTION(_FILE)`, `BODY_STREAM`, `BODY_VOICE` and `BODY_LANGUAGE`
make the env's body only; the rest are the host's. A malformed value stops
the start.

## 6. Open

- **The world** (UNIT-125) plays space: pairs mouths with ears and points sources at
  organs by its laws, answers `look_around`, and hands what an observer perceives of a
  body (`appearance`) to other bodies' senses.
- **Organs for the head**: opening, closing and pairing as MCP tools (close the eyes,
  pick up a phone).
- **A thing's output to other organs**: skin (vibration); audio to the ear (hearing takes
  words only today); a raw device stream to an organ (a web call's audio).
- **A tap by a head's own word**: taps are the API's only, no MCP tool attaches one.
- **A thing's state on picking up**: the body reads a resource only when it is updated;
  what a thing shows at the moment it comes to hand waits for its next update.
- **Who keeps a thing's credentials**: today whoever plays space sends them with the
  `PUT`, and the body keeps them in memory only.
- **A changed spec in place** — today another spec makes the body anew (its sessions
  reopened), acceptable while bodies are few.
- **A sense lost without a word** is noticed (§2.1, UNIT-285), at most `BODY_SENSE_CHECK` after it is
  back; what came meanwhile is lost.
