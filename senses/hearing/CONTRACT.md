# hearing — contract

The sense of hearing. It takes in sound in real time, and words already heard elsewhere, and
reports what it recognised. It decides nothing: whether a start interrupts anybody, whether a turn
is over, what a silence or a tone means for a call is its reader's.

```
 a line, a mouth ──RTP audio_in──────▶ hearing ──▶ hearing_events
 words heard ──POST hearing_in, SenML─▶    │         speechrecog.*, dtmfrecog.*, …
                                 VAD, STT, voice and sound engines
```

## 1. What it recognises

What is looked for in the sound is chosen per session, by `recognize`. What was not asked for
costs nothing, and its engine is not called.

| Recogniser | Reports | Resource |
|---|---|---|
| `speech` | utterances, transcribed | `speechrecog` |
| `dtmf` | keys of a telephone keypad sent in the sound, in runs | `dtmfrecog` |
| `tones` | the tones of a given plan: ringback, busy, SIT, a beep, fax | `tonerecog` |
| `level` | silences, and the sound's level | `levelrecog` |
| `quality` | RTP loss and jitter | `qualityrecog` |
| `voice` | a speaker embedding of each utterance; only beside `speech` | `voicerecog` |
| `sound` | kinds of sound: speech, music, a dog, a beep | `soundrecog` |

Nothing heard is stored.

## 2. Tools

MCP over streamable HTTP, stateless, on `/mcp`. Sessions live in memory: after a restart there are
none. `_meta.traceparent` of `open` is on every event of the session.

### 2.1 `open(…)` → `session_id`, `audio_in`, `hearing_in`

```json
{"session_id": "hr-7d02c1aa", "audio_in": "hearing:44017", "hearing_in": "http://hearing:8080/in/hr-7d02c1aa"}
```

Every argument is optional. Absent, the variable beside it holds, or its default.

| Argument | Variable, default | Meaning |
|---|---|---|
| `recognize` | `["speech"]` | a list of §1's names. `[]`: nothing in the sound, only `hearing_in` is heard |
| `speech_language` | none | ISO 639-1 (`ru`), a hint to STT; empty: it guesses. Also the `language` of words from `hearing_in` |
| `stt_model` | `STT_MODEL`, `stt` | OpenAI's `model` |
| `stt_prompt` | none | OpenAI's `prompt`, sent with every utterance |
| `stt_timeout_ms` | `HEARING_STT_TIMEOUT`, `15s` | how long one transcription may take; above zero |
| `onset_ms` | `HEARING_ONSET`, `200ms` | speech this long is reported as begun |
| `merge_window_ms` | `HEARING_MERGE_WINDOW`, `400ms` | a pause this long ends an utterance |
| `preroll_ms` | `HEARING_PREROLL`, `300ms` | sound before the speech that goes to STT with it; `0`: none |
| `idle_timeout_ms` | `HEARING_IDLE_TIMEOUT`, `2m` | no packet and no pack this long closes the session; the argument's `0`: never |
| `dtmf_interdigit_ms` | `HEARING_DTMF_INTERDIGIT`, `2s` | a pause this long completes a run of keys |
| `dtmf_term_char` | none | one key (`0`–`9`, `*`, `#`, `A`–`D`) that completes the run, as its last |
| `tones_plan` | `HEARING_TONES_PLAN`, none | the tones to know: `"eu"`, `"na"`, or a plan (§3, Tones). The variable takes a name only |
| `level_silence_dbfs` | `HEARING_LEVEL_SILENCE_DBFS`, `-40` | below this is silence; below zero |
| `level_silence_ms` | `HEARING_LEVEL_SILENCE`, `2s` | a silence this long is reported |
| `level_interval_ms` | `HEARING_LEVEL_INTERVAL`, `1s` | the window the level is told over |
| `quality_interval_ms` | `HEARING_QUALITY_INTERVAL`, `5s` | how often the figures are told |
| `sound_window_ms` | `HEARING_SOUND_WINDOW`, `2s` | the window classified; 500 to 30000 |
| `sound_min_score` | `HEARING_SOUND_MIN_SCORE`, `0.3` | a class scoring less is not there; up to 1 |

`0` keeps the deployment's value, except where the table says otherwise. An argument named for a
recogniser (`dtmf_…`) is refused without it in `recognize`; speech's are ignored without `speech`.
A body's ear, always there, is opened with `idle_timeout_ms: 0`.

### 2.2 `close(session_id)` → `{"ok": true}`

What was reported begun is completed with what there is, then comes `session-closed`. Closing a
closed session is `ok`, with no second event.

### 2.3 Error codes

Tool errors begin with one:

| Code | When |
|---|---|
| `capacity` | `HEARING_MAX_SESSIONS` are open, or no `audio_in` port is free |
| `unsupported_recognizer` | `recognize` has an unknown name |
| `unknown_session` | no such session; for `set_params`, a closed one too |
| `bad_argument` | a value outside §2.1, a timing below zero; an argument without its recogniser; `voice` without `speech`; `tones` with no plan, or a wrong one; `set_params` without `speech_language` |

### 2.4 `set_params(session_id, speech_language)` → `{"ok": true}`

Changes a live session's language; `""` clears it. It holds from the next utterance: one that has
begun, reported or not, keeps its own. No event says so. `language` of a recognition does not tell
that a speaker changed language: STT given a hint answers with the hint.

## 3. Events

Stream `hearing_events`, [`contracts/events.md`](../../contracts/events.md); `ce_source`
`/senses/hearing`, `ce_subject` the session. Each has `session_id`, and all but `session-closed`:
`request_id`, `source`, `input_type` (the recogniser's name), `started_at`. Every
`recognition-complete` adds `completion_cause` (`success` unless said below) and `ended_at`.

| `ce_type` | When | Its own fields |
|---|---|---|
| `speechrecog.start-of-input` | speech has lasted the onset | |
| `speechrecog.recognition-complete` | it ended | `text`, `language`, `model`, `error`; from `hearing_in` also `is_state`, `visit` |
| `dtmfrecog.start-of-input` | a run's first key is heard | |
| `dtmfrecog.recognition-complete` | the run is complete | `digits` (`"1234#"`) |
| `tonerecog.start-of-input` | a tone is recognised | `tone` |
| `tonerecog.recognition-complete` | it ended | `tone`, `cadence`, `cycles` |
| `levelrecog.start-of-input` | a silence has lasted long enough | `finding`: `silence` |
| `levelrecog.recognition-complete` | the silence ended, or a window passed | `finding`: `silence` or `level`; `level_dbfs`, `peak_dbfs` |
| `qualityrecog.recognition-complete` | every interval, and at the source's end | `final`, `received`, `expected`, `lost`, `late`, `reordered`, `duplicated`, `jitter_ms` |
| `voicerecog.recognition-complete` | for each utterance | `embedding`, `dim`, `model`, `error`, `joined`, `speech_ms` |
| `soundrecog.start-of-input` | a class appears | `sound`, `score` |
| `soundrecog.recognition-complete` | it is gone | `sound`, `score`, `peak_score`, `windows`, `model` |
| `speechrecog.session-closed` | the session is over, whatever it recognised | `reason`: `closed` or `idle` |

**`source`** is who was heard: the name the sender gives (§4.1, Named; §4.2), else its SSRC as 8
lowercase hex digits (`000a11ce`).

**Promised:**

- every `start-of-input` has exactly one `recognition-complete` of the same resource and
  `request_id`; what is open when its source leaves or the session ends is completed then;
- every session ends with one `session-closed`, its last event;
- one source's events of one resource come in order, its utterances in sound not overlapping.
  Different sources and resources interleave, and none waits for another.

An event Redis does not take is lost, and only the log says so.

**Times** are hearing's clock, RFC 3339, UTC, to the millisecond, placed by the RTP timestamps of
the packets, so jitter does not move them. A sender that stops sending is timed by the clock: to
every recogniser but `quality` it is silent.

### Speech

- **Onset.** `start-of-input` comes an onset after speech began; `started_at` is when it began. It
  is the earliest signal there is, the one for barge-in.
- **Short.** A burst under the onset may be a word. With `HEARING_SHORT=transcribe` it goes to STT
  after the merge window, and if words come back both its events go out together, late. No words, a
  failure, or more than 50 letters per second of onset (10 at 200 ms: STT inventing a sentence): nothing is
  reported. With `drop` it never is.
- **Merge.** A shorter pause than the merge window does not end an utterance. `ended_at` is when the
  speech ended.
- **Pre-roll** is padding for STT: `started_at` does not count it.
- **Cut.** At `HEARING_MAX_UTTERANCE` an utterance is ended, and another begins at once.

| `completion_cause` | When |
|---|---|
| `success` | words came |
| `success-maxtime` | words came, of an utterance that was cut |
| `no-match` | `text` is empty |
| `recognizer-error` | STT failed or was late: `text` empty, `error` one line of at most 200 characters, keys blanked |

`language` is what STT reports. `model` is who transcribed: the router's deployment
(`x-litellm-model-id`), else the answer's `model`, else the one asked for; on an error, the one
asked for. A short burst and words from `hearing_in` have no `model`.

### DTMF

A key is both its tones for 40 ms or more, each at least -38 dBFS; 20 ms never is one. A pause of 40
ms parts two presses of one key, 20 ms does not. Speech is no key. Keys sent out of band (RFC 4733)
are not heard. A run is complete at the inter-digit pause or the term char. For every key on its
own, set a short `dtmf_interdigit_ms`. Times are within 10 ms.

### Tones

Only the plan's tones are reported, each that fits. `eu` has `ringback`, `busy`, `congestion`,
`dial`, `sit`, `beep`, `fax-cng`, `fax-ced`; `na` has `reorder` in place of `congestion`. They are
in [`tone_plans/`](tone_plans/), in the shape a session's own takes:

```json
{"plan": "mine", "hz_tolerance": 15, "tones": [
  {"name": "busy", "cadence": [{"hz": [425], "on_ms": [350, 650], "off_ms": [350, 650]}]},
  {"name": "beep", "once": true, "hz_tolerance": 25, "cadence": [
    {"hz": [1000], "on_ms": [150, 2000], "off_ms": [300, 0]}]},
  {"name": "dial", "cadence": [{"hz": [425], "on_ms": [3000, 0]}]}]}
```

- A step is one frequency, or two together (`hz`, 100–3900, more than twice the tolerance apart),
  sounding for `on_ms`, then silent for `off_ms`, each `[min, max]`; `on_ms` min is at least 40.
- `hz_tolerance`, either side, is the tone's or the plan's: required, at most 200.
- Steps repeat unless the tone is `once`. Each needs `off_ms`, but for a `once` tone's last
  and a continuous tone's only one.
- A max of `0` is no bound: for the `on_ms` of a continuous tone (one step, no `off_ms`), and the
  last `off_ms` of a `once` tone.
- At most 64 tones, 8 steps each, 64 KiB. `plan` and `about` are for people. Names are unique; an
  unknown field is refused.

| Tone | Recognised |
|---|---|
| repeating | once its whole cadence and its first step again were heard: `eu`'s busy after 1.5 s, ringback after 6 |
| `once` | after its last step and the silence asked after it; both events together |
| continuous | once it has sounded its min |

`started_at` is its first burst's start, `ended_at` its last one's end. It ends when the cadence
breaks. `cadence` is each step as measured, on average: `{"hz": [425.1], "on_ms": 498, "off_ms":
502}`, `off_ms` absent if none was heard; `cycles`, how many times it was heard whole. A dropout of
up to 60 ms does not part a burst.

### Level

Levels are dBFS, to 0.1: a full-scale sine is `-3`, nothing at all is `-96`. Sound is read in blocks
of 20 ms, and one block at the threshold ends a silence. Time with no packets is silence.

- `finding: silence`: both events share a `request_id`; the levels are the silence's own.
- `finding: level`: one window, with no start; `level_dbfs` its RMS, `peak_dbfs` its loudest sample.
  A window with no packets is not reported, the last may be partial.

### Quality

Counted from the source's first packet, never reset; no start. `started_at` and `ended_at` are the
first and latest arrivals. A source that sends nothing reports nothing until its `final: true`.

| Field | Counts |
|---|---|
| `received` | every packet, of any payload type, copies and late ones too |
| `expected` | by sequence numbers, first to highest |
| `lost` | expected, not arrived so far |
| `late` | arrived after its place was played as silence |
| `reordered` | arrived after a higher number; late ones too |
| `duplicated` | copies, within the last 4096 numbers |
| `jitter_ms` | RFC 3550's interarrival jitter |

### Voice

One event per utterance, no start, with the utterance's `request_id` and times; it may come before
or after the words. `embedding` is the engine's vector, `dim` its length. Vectors of two `model`s
are not comparable; comparing and remembering voices is the reader's. Words from
`hearing_in` have no voice.

- Under `HEARING_VOICE_MIN` an utterance is not measured: `no-match`, no `embedding`.
- **Joined.** A source that has said only such ones is measured once by all of them, when their
  speech makes `HEARING_VOICE_JOINED_MIN`: one event more, with its own `request_id`, `joined` (their
  `request_id`s) and `speech_ms`. Two people on one source make one joined voice.
- The engine failed: `recognizer-error`, `error` as speech's, `model` the one asked for. A joined
  measurement is tried again at the next short utterance.

### Sound

Each window of a source is classified by the engine; `sound` is its class (AudioSet's, `Music`,
`Dog`). A class in consecutive windows is one span; spans of different classes overlap. At most 10
classes of a window are seen.

`start-of-input` comes when the first window is back, about a window after the sound began.
`score` there is that window's, 0 to 1, each class on its own; at the end, the mean over `windows`,
with `peak_score` the highest. The spans end at a gap of more than half a window, at a window the
engine failed on, and when the sender is quiet for a window. A window cut short is
classified if at least half is there.

## 4. Input

### 4.1 `audio_in`: RTP

UDP, a port per session. `audio_in` names it by `AUDIO_IN_HOST` as given: the sender resolves it.

| Payload type | Format |
|---|---|
| 0, 8 | PCMU, PCMA, 8 kHz |
| 96 | L16, 48 kHz, mono, network byte order |

Others are dropped.

- **Every SSRC is a source of its own**, never mixed with another; SSRC 0 is not heard. Over
  `HEARING_MAX_SOURCES` a new one is dropped. One silent for `HEARING_IDLE_TIMEOUT`, whatever the
  session's own timeout, leaves; if it sends again it is heard anew.
- **Named.** A sender may say who it is: its CNAME in an RTP header extension (RFC 7941), RFC 8285's
  two-byte form (`0x1000`), local identifier `1`. It is a URN (`urn:body:mira:`) of letters, digits
  and `: . / _ -`, at most 255; anything else is passed over. Say it on the first packet; it holds
  while the source stays. Another name makes another `source` from that packet on. Two SSRCs of one
  name are heard apart, told under one `source`. It is believed.
- **Payload types may change** within an SSRC. PCMU to PCMA goes on without a seam; between 8 and 48
  kHz the source starts over under the same `source`, losing at most 60 ms.
- Packets are put in order within 60 ms; a lost one is silence.

### 4.2 `hearing_in`: words already heard, SenML

`POST {hearing_in}` with a SenML pack (RFC 8428), `application/senml+json` (`application/json` is
taken too), at most 1 MiB. A record is known by the last segment of its name; the name before it is
the sender, the events' `source`:

```json
[{"bn": "urn:body:mira:", "bt": 1795813200, "n": "start-of-input", "vs": "speech"},
 {"n": "speech", "t": 4.2, "vs": "Is anyone there?"}]
```

| `n` | `vs` | Becomes |
|---|---|---|
| `start-of-input` | `speech` | `start-of-input`: the sender began to speak, its words to follow, in this pack or a later one |
| `speech` | the words | that input's `recognition-complete`; with none begun, both events together |

Two fields beside SenML's, on a `speech` record, are passed on in its `recognition-complete`, and
absent there if absent here: `is_state` (`true`: it tells what is there, not what happened) and
`visit` (a string, the sender's mark). They are the record's own, not carried to the next.

- Times are `bt` + `t`: absolute, or under 2^28 relative to arrival. Without a beginning,
  `started_at` and `ended_at` are both the record's; with one, `ended_at` is never before
  `started_at`.
- **Blank words** end a beginning, `no-match`; with none begun they are refused.
- A beginning is ended `no-match` by the sender's next one, by `HEARING_WORDS_TIMEOUT`, and by the
  session's end. Words that come later stand alone.
- An `is_state` record stands alone and ends no beginning.
- A sender told in words must not be recognised in the sound too, or it is heard twice: open such an
  ear without `speech`.

A pack is taken whole or not at all, and reported in order. Refusals are `{"error": "<code>: …"}`.

| Answer | When |
|---|---|
| `202` `{"accepted": n}` | its events were sent |
| `400` `bad_input` | not of this shape: an empty pack, another record, no sender, no `vs`, a field ending in `_` |
| `404` `unknown_session`, `410` `closed` | no such session: open another |
| `413`, `415` `bad_input` | over 1 MiB; another `Content-Type` |

## 5. Config

Variables that an argument of `open` overrides are in §2.1. A value that cannot be read gives the
default, but a wrong `HEARING_STT_TIMEOUT` or `HEARING_TONES_PLAN` stops hearing at start.

| Variable | Meaning | Default |
|---|---|---|
| `REDIS_ADDR` | where `hearing_events` is | required |
| `PORT` | MCP, `hearing_in`, health | `8080` |
| `STT_URL`, `STT_KEY` | OpenAI's `/audio/transcriptions`, a router or an engine; its bearer | `http://litellm:4000/v1`, none |
| `HEARING_VAD` | `silero`, or `energy`, in process | `silero` |
| `VAD_URL` | [`engines/vad/silero`](../../engines/vad/silero/) | `http://vad:8096` |
| `HEARING_ENERGY_THRESHOLD` | `energy`: RMS above this is speech | `500` |
| `HEARING_SHORT` | `transcribe` or `drop` | `transcribe` |
| `HEARING_MAX_UTTERANCE` | the longest utterance | `25s` |
| `HEARING_WORDS_TIMEOUT` | how long words may follow their beginning; longer than the sender's longest phrase | `2m` |
| `HEARING_MAX_SESSIONS` | sessions at once | `4` |
| `HEARING_MAX_SOURCES` | sources at once in a session | `8` |
| `AUDIO_IN_HOST` | the name in `audio_in` | `hearing` |
| `AUDIO_IN_PORT_MIN`, `AUDIO_IN_PORT_MAX` | its UDP ports, one a session | `44000`, `44199` |
| `HEARING_IN_URL` | the base of `hearing_in` | `http://hearing:8080` |
| `VOICE_URL`, `VOICE_KEY`, `VOICE_MODEL` | [`engines/voice/sherpa`](../../engines/voice/sherpa/), its bearer, the `model` named | `http://voice:8097/v1`, none, `voice` |
| `HEARING_VOICE_MIN` | the shortest utterance measured | `1s` |
| `HEARING_VOICE_JOINED_MIN` | how much speech short ones make together to be measured | `2s` |
| `SOUND_URL`, `SOUND_KEY`, `SOUND_MODEL` | [`engines/sound/sherpa`](../../engines/sound/sherpa/), the same | `http://sound:8098/v1`, none, `sound` |

The VAD, voice and sound engines have 15 s to answer. `GET /health`: `{"status": "ok"}`.

## 6. Limits

- No authorisation: whoever reaches it is taken in. The network in front of it decides who does.
- No echo cancellation: its own side's voice, echoed on the line, is heard as speech.
- No partial transcripts.
- A failing VAD sounds like silence; only the log tells.
- Quiet speech (under about -30 dBFS, telephone band) after long louder sound may be missed by
  Silero: no `start-of-input`.

## 7. Vocabulary: MRCPv2

`speechrecog` and `dtmfrecog` are MRCPv2's recognizers (RFC 6787 §9), with its completion causes.
There is no RECOGNIZE and no grammar: an open session listens all the time. Results are plain
fields, not NLSML. `input_type` is what the person did: words from `hearing_in` are `speech` too.
The other resources are hearing's own, in the same shape.

## 8. The shape of a recogniser

A recogniser `<name>` has its own resource, `start-of-input` when something begins,
`recognition-complete` when it is over, and its finding in fields of its own. A measurement, which
has no beginning, has only `recognition-complete`. One that does both says which in `finding`.
Its arguments are `<name>_…`, their defaults `HEARING_<NAME>_…`.
