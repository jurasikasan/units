# abilities/speaking — contract (C4)

The ability to speak: text in, speech out as audio in real time, and a report of what went out.
Its driver opens a session, a voice and a place to send audio to, and feeds it text. What to say,
in which voice and when to stop is the driver's; speaking decides nothing and does not listen.

```
 driver ──open, speak, append, stop…──▶ speaking ──RTP, L16 48 kHz──▶ `to`: a line, a recorder
                                         │    └──▶ speech_events: speech-marker, speak-complete
                                         └──POST {TTS_URL}/audio/speech, a sentence at a time
```

## 1. What it is

- **Tools** over MCP, streamable HTTP, stateless, on any path of `PORT`; mcp-hub's name for it is
  `speech`. They are the verbs of MRCPv2's synthesizer (§7). `open`, `speak` and `append` answer at
  once; what follows comes as events.
- **Synthesis** is an engine's, by OpenAI's `POST /v1/audio/speech`: a router (LiteLLM) or one
  engine. A voice is `<engine>_<voice>`, cut at the first `_`: `piper_irina` is `model` `piper`,
  `voice` `irina`. The engine must answer `200` with a WAV, PCM16 mono, at any rate.
- **A voice is not looked up.** Only the shape of its name is checked; a voice the engine does not
  have fails the phrase it was to say, cause `error`. Engines list theirs at `GET /v1/audio/voices`.
- **A session lives in memory**: after a restart there is none, and no event tells its end.

`GET /health`: `{"status": "ok"}`.

## 2. Tools

| Tool | In | Out |
|---|---|---|
| `open` | `to`, `voice_name`, `codec`? | `session_id`, `spk-…` |
| `speak` | `session_id`, `text`, `voice_name`?, `synthesis_timeout_ms`?, `kill_on_barge_in`?, `more`? | `request_id`, `utt-…` |
| `append` | `session_id`, `request_id`, `text`, `more`? | `ok` |
| `stop`, `barge_in_occurred`, `close` | `session_id` | `ok` |

Errors are MCP tool errors (`isError: true`) whose text begins with a code of §2.5.

### 2.1 `open`

| Argument | Meaning |
|---|---|
| `to` | `host:port`, UDP, where the RTP goes: a line's `audio_in`. Resolved once, here |
| `voice_name` | the session's voice. No default, no substitute |
| `codec` | `L16`, the default and the only one |

Over `SPEECH_MAX_SESSIONS` it fails at once, `capacity`. `_meta.traceparent` of the call is on every
event of the session.

### 2.2 `speak`

Adds one phrase to the session. Phrases play one after another, in the order of `speak`. A phrase
is cut into sentences, after `.` `!` `?` `…` followed by whitespace; each plays as soon as it is
synthesised. Synthesis runs one sentence ahead, into the next phrase too, so a reply said a
sentence to a `speak` has no gap of synthesis in it.

| Argument | Meaning | Default |
|---|---|---|
| `text` | with a letter or a digit in it (Unicode L or N), or it is refused, `nothing_to_say`: nobody would hear `"..."` | required |
| `voice_name` | this phrase's voice only, of another engine too. The stream goes on unbroken, so a call changes language in one session | the session's |
| `synthesis_timeout_ms` | > 0: the longest the line waits for a sentence of this phrase | `SPEECH_SYNTHESIS_TIMEOUT` |
| `kill_on_barge_in` | `false`: `barge_in_occurred` leaves the phrase playing (§2.4); `stop` and `close` still cut it | `true` |
| `more` | `true`: the phrase stays open, and `append` feeds it | `false` |

A `speak` refused has no `request_id` and no `speak-complete`; every other gets exactly one (§3).

**The synthesis timeout** is counted from when a sentence is due: its text is complete, and the
phrase's turn has come or the sentence before has played. Past it the phrase ends there, cause
`error`, and the next one plays. It bounds silence, not the length of a phrase. It is the only
bound speaking puts on synthesis. A router's or a cache's in front of the engine counts from the
request, which is made earlier: set those longer, or they fail the phrase first.

**A phrase that grows**, for text a model is still writing, is one phrase: one `request_id`, one
`speak-complete` over all its text. While it is open:

- a sentence plays once its end **and the whitespace after it** have come (`3.` may yet be
  `3.14`); the rest waits for more text or the close;
- phrases behind it wait until it is closed and played;
- with no `append` for `SPEECH_APPEND_TIMEOUT` it is closed, as if its last text had come.

#### `append`

Adds `text`, any at all: a space, half a word. `more: true` keeps the phrase open; absent or
`false` closes it, and its rest plays. `not_open` when the phrase takes no more: closed, cut,
failed, over, or not of this session. Nothing of that text is played: the feeder learns here to stop.

### 2.3 `close`

Ends the session: what plays is cut at the next frame, what is queued is dropped, synthesis is
abandoned. Every phrase gets its `speak-complete`, cause `cancelled`, then comes `session-closed`,
all before the call returns. Closing a closed session is `ok`, with no second event.

A session with nothing queued or playing, and no call, for `SPEECH_IDLE_TIMEOUT` closes by itself,
reason `idle`. An open phrase keeps it alive.

### 2.4 `stop`, `barge_in_occurred`

Both cut as `close` does and keep the session: a later `speak` plays on in the same RTP stream.
On a quiet session they are `ok`. Do not close and open instead: the new session is another SSRC,
and a device may take its `audio_in` from the first one only.

- **`stop`** is the driver's own word: every phrase is cut, cause `cancelled`. Their
  `speak-complete`s are out before it returns.
- **`barge_in_occurred`** says the other side started talking: cause `barge-in`, and a phrase
  with `kill_on_barge_in: false` is kept. It plays, in its turn if it was queued. A phrase cut
  behind a kept one will not play, but its `speak-complete` comes in its turn, after the kept one's;
  the call waits only for those ahead of the first kept one.

### 2.5 Error codes

| Code | When |
|---|---|
| `capacity` | `SPEECH_MAX_SESSIONS` are open |
| `unknown_voice` | `voice_name` is not `<engine>_<voice>` |
| `bad_target` | `to` is not `host:port`, or its host does not resolve |
| `unsupported_codec` | `codec` is not `L16` |
| `unknown_session` | no such session, or it has closed (`close` of a closed one is `ok`) |
| `bad_argument` | `synthesis_timeout_ms` ≤ 0 |
| `nothing_to_say` | `speak`'s text has no letter or digit |
| `not_open` | `append` to a phrase that takes no more (§2.2) |

## 3. Events

Stream `speech_events`, [`contracts/events.md`](../../contracts/events.md); `ce_source`
`/abilities/speaking`, `ce_subject` the session, in `data` as `session_id` too.

| `ce_type` | When | `data` beside `session_id` |
|---|---|---|
| `speechsynth.speech-marker` | the first frame of a sentence went out | `request_id`, `text`, `rtp_timestamp`, `model`, `cached`? |
| `speechsynth.speak-complete` | a phrase was played, cut, dropped or failed | `request_id`, `completion_cause`, `spoken`, `models`, `kept_on_barge_in`? |
| `speechsynth.session-closed` | the session is over; its last event | `reason`: `closed`, `idle` |

`speak-complete`s of a session come in the order of `speak`, each after its phrase's markers. An
event Redis does not take is lost: it is not sent again, and speech goes on.

**`speech-marker`**

- `text` — the sentence. One that never started has no marker.
- `rtp_timestamp` — of that first frame (§4). A listener finds the sentence in the sound by it, not
  by when the event arrived: the two travel apart.
- `model` — who said it: the answer's `x-litellm-model-id` (a router's deployment), else the
  voice's engine. It may differ between sentences of a phrase.
- `cached` — `true`, and only then there, when a cache in front of the engine had it ready
  (`X-Cache: HIT`, as `engines/tts/cache` answers).

**`speak-complete`**

- `completion_cause` — RFC 6787 §8.4.4's:

| Cause | When |
|---|---|
| `normal` | the whole text went out |
| `barge-in` | cut by `barge_in_occurred` |
| `cancelled` | cut by `stop`, or by the session's closing |
| `error` | a sentence failed to synthesise, was not ready in time, or could not be sent. The phrase ends there, and the session goes on |

- `spoken` — the beginning of the text that went out, cut at a word: a word more than half sent
  counts. `""` when nothing did.
- `models` — the markers' `model`s, in order; `[]` when nothing went out.
- `kept_on_barge_in` — `true`, and only then there, when a `barge_in_occurred` left the phrase. The
  cause is of what ended it afterwards.

Spoken is **sent**, not heard: what the far end played is behind the device's buffer. Who needs that
asks the device.

## 4. Audio out

RTP over UDP to `to`, one SSRC for the session's whole life.

| | |
|---|---|
| Codec | `L16`, 48 kHz, mono, network byte order (RFC 3551), payload type 96 |
| Packet | 20 ms: 960 samples, 1920 bytes |
| Pace | one per 20 ms, so a device forwards what comes |
| Silence | nothing is sent. The sequence goes on by one, the timestamp by the time that passed |

It is 768 kbit/s a session, for one box or a LAN. Narrowing it to what a medium carries (8 kHz of a
phone, Opus of a browser) is the device's. Speaking opens no port for audio: it only sends.

## 5. Config

| Variable | Meaning | Default |
|---|---|---|
| `TTS_URL` | an OpenAI-shaped audio base, a router or an engine | `http://litellm:4000/v1` |
| `TTS_KEY` | its bearer; empty for an engine | empty |
| `REDIS_ADDR` | where `speech_events` is; nothing is served until it answers | `localhost:6379` |
| `PORT` | MCP and health | `8080` |
| `SPEECH_MAX_SESSIONS` | sessions at once | `4` |
| `SPEECH_IDLE_TIMEOUT` | a quiet session's life (§2.3) | `2m` |
| `SPEECH_SYNTHESIS_TIMEOUT` | the wait for a sentence when `speak` names none (§2.2) | `10s` |
| `SPEECH_APPEND_TIMEOUT` | an open phrase's wait for its next `append` (§2.2) | `10s` |

The limits must be positive: with any other value it does not start.

## 7. Where it leaves MRCPv2

Verbs, events and causes are of the synthesizer resource, `speechsynth` (RFC 6787 §8). Who knows it
should know what differs:

- A phrase cut by STOP or BARGE-IN-OCCURRED still gets its SPEAK-COMPLETE. MRCP sends none.
- A barge-in is decided per phrase. In MRCP the one playing decides for the whole queue.
- `spoken` is text, and a SPEECH-MARKER comes with each sentence. MRCP reports SSML `<mark>`s.
- `append`, `more` and `session-closed` have nothing of MRCP behind them, and a session is opened
  by a tool, not over SIP.
