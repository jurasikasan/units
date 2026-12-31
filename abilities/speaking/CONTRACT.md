# abilities/speaking — contract (C4)

Revision 11. Revision 11 (UNIT-294) makes the synthesis timeout the only bound on a piece's
synthesis (§2.2): a fixed 30 s of speech's own cut a slower one whatever the setting said. Revision 10 lets a phrase grow (UNIT-241): `speak` with `more` leaves it open,
`append` feeds it (§2.2), its sentences playing as each is complete — for text a model is
still writing. Revision 9 names who said each sentence: `model` (and `cached`) on
`speech-marker`, `models` on `speak-complete` (§3), so behind a router with providers in
order the evidence shows which one spoke a line. Revision 8 lets a `speak` name its own voice: `voice_name` (§2.2), MRCPv2's
Voice-Name per SPEAK, for that phrase only, the session's stream going on. Revision 7 marks where each sentence starts in the stream:
`speechsynth.speech-marker` (§3), MRCPv2's SPEECH-MARKER by the RTP clock. Revision 6 lets the one who speaks decide, per phrase, whether a barge-in
cuts it: `kill_on_barge_in` (§2.2, §2.4), MRCPv2's Kill-On-Barge-In. Revision 5 gives `speak` a deadline: `synthesis_timeout_ms` (§2.2), how long
the line may wait for a piece of a phrase's audio before the phrase fails. Revision 3 took MRCPv2's vocabulary (§7): `say` → `speak`, `hush` → `stop`,
`barge_in_occurred` added, `utterance.spoken` → `speechsynth.speak-complete` with a
completion cause. Revision 4 names what went out `spoken` (it was `heard`): the ability knows
what it sent, not what anyone heard.

## 1. What it is

The ability to speak: it turns text into speech in real time and sends it
somewhere as audio. Whoever drives it opens a session — a voice and a place to send
audio — and feeds it text; speech assembles the text into speakable pieces, has them
synthesised, plays them out at the pace of speech and reports what went out.

- **Tools** over MCP, through mcp-hub under the server name `speech`: `open`, `speak`,
  `append`, `stop`, `barge_in_occurred`, `close` — the synthesizer verbs of MRCPv2 (RFC
  6787 §8, §7 here), and `append` for a phrase that grows. Each returns at once; what
  follows comes as events.
- **Audio** goes out as RTP to the address given at `open` (§4). speech does not know
  what is behind it — a phone line, a browser line, a recorder.
- **Events** on the Redis stream `speech_events`, in the envelope of
  [`contracts/events.md`](../../contracts/events.md).
  `ce_source` is `/abilities/speaking` (the ability), `ce_type` is the MRCP resource's
  (`speechsynth.*`), `ce_subject` is the `session_id`.
- **Synthesis** is a TTS engine's, through OpenAI's `POST /v1/audio/speech` —
  a router (LiteLLM) or one engine at `TTS_URL`. speech calls it per piece. A voice is
  named `<engine>_<voice>` (`piper_irina`); the engine is OpenAI's `model`, the rest its
  `voice`. The engine answers WAV at its own rate and speech brings it to 48 kHz.

### What it does not do

- does not know devices: no SIP, no WebRTC, no G.711. A device turns speech's RTP into
  its own medium (phone into G.711 at 8 kHz, a browser line into Opus over DTLS);
- does not keep or consult a voice catalogue: each engine lists its voices at
  `GET /v1/audio/voices`, and a voice is checked where it is stored (a subject). `open`
  and `speak` check only the name's shape; a voice the engine does not have fails the
  phrase it was to speak (cause `error`);
- does not choose what to say, in which voice, or when to stop — its driver does;
- does not listen: hearing is a sense of its own (`senses/hearing`);
- does not stop on its own: whether someone interrupted is the driver's call, and
  `stop` or `barge_in_occurred` (§2.4) is how it says so.

## 2. Tools

Errors are MCP tool errors (`isError: true`) whose text starts with a code from §2.5.

### 2.1 `open(to, voice_name, codec?)` → `session_id`

| Argument | Required | Meaning |
|---|---|---|
| `to` | yes | `host:port` (UDP) the RTP goes to — e.g. a phone line's `audio_in` |
| `voice_name` | yes | `<engine>_<voice>` (MRCP Voice-Name, §8.4.6); no default, no substitute |
| `codec` | no | `L16` (default) — the only one in this step; `opus` later (§4) |

```json
{"to": "phone:43012", "voice_name": "piper_denis"}
```
```json
{"session_id": "spk-3e9a10c4"}
```

Over the session limit `open` fails at once with `capacity`; it does not queue.

### 2.2 `speak(session_id, text, synthesis_timeout_ms?, kill_on_barge_in?, voice_name?)` → `request_id`

SPEAK. Adds one whole utterance to the session. Utterances play one after another, in the
order of `speak` (FIFO); within one, the text is cut into pieces at sentence ends and each
piece is synthesised and played as soon as it is ready. Synthesis runs one piece ahead
of playback, across utterances too: the next utterance's first piece is synthesised while
the current one plays, so a reply said sentence by sentence has no synthesis gap between
its sentences.

```json
{"session_id": "spk-3e9a10c4", "text": "Добрый день. Ваш заказ готов к выдаче."}
```
```json
{"request_id": "utt-5c21d0e7"}
```

Every `request_id` gets exactly one `speechsynth.speak-complete` (§3).

**Nothing to say aloud.** Text with no letter or digit (Unicode L or N) — `"?"`, `"..."`,
`"—"`, `""` — is refused at once, `nothing_to_say: nothing to say aloud`: an engine makes
silence of it, and a phrase reported spoken that nobody could hear tells the speaker it
was heard. No `request_id`, no `speak-complete`. Text with one letter or digit is spoken
whole, its punctuation too.

**A deadline per phrase.** `synthesis_timeout_ms` (optional, > 0; default
`SPEECH_SYNTHESIS_TIMEOUT`, 10 s) is how long the line may wait for a piece of this
phrase's audio. The clock starts when the piece is due — when the phrase's turn comes,
or the piece before it has played — not when its synthesis began, so time it spent
synthesising while something else played is not counted. Past it the phrase ends there:
cause `error`, `spoken` up to the piece, its synthesis abandoned, and the next phrase
plays. It bounds silence, not length: a long phrase whose pieces come in time plays to
the end. A stalled engine silences the call for at most this long per phrase; what to
do then (a filler, another voice, giving up) is the driver's.

It is the only bound speech puts on a piece's synthesis: the request to the engine has none
of its own and is dropped when the phrase ends, by this deadline or cut. What stands between
speech and the engine has its own (a router's timeout; `CACHE_UPSTREAM_TIMEOUT` of
`engines/tts/cache`, 60 s by default), counted from when the request is made — which, a piece
ahead, is before the piece is due. Set those longer than this one, or they fail the phrase
first, cause `error`.

**Whether a barge-in cuts it.** `kill_on_barge_in` (optional, default `true`; MRCP's
Kill-On-Barge-In, RFC 6787 §8.4.2): `false` keeps the phrase playing through
`barge_in_occurred` (§2.4) — "this one is important, let me finish". `stop` and `close`
cut it all the same. Whether a call lets itself be talked over is the driver's default;
this is how it overrides it per phrase.

**Another voice for this phrase.** `voice_name` (optional, `<engine>_<voice>`; MRCP's
Voice-Name on SPEAK, RFC 6787 §8.4.6) is this phrase's voice only: the next `speak`
without one is in the session's voice from `open` again. A name not of that shape is
`unknown_voice` at `speak`, no `request_id`; a voice the engine does not have fails the
phrase, cause `error`, as with the session's voice. The engine may be another one than
the session's: every piece is brought to 48 kHz whatever the engine's rate, so the line
does not notice — the same SSRC, the sequence and the timestamp going on (§4). This is
how one call changes language without a second session, which a device taking its
`audio_in` from the first SSRC only could not hear.

**A phrase that grows** — text a model is still writing, a few characters at a time.
`more: true` on `speak` leaves the utterance open after its text; `append` (below) feeds it,
and the `append` without `more` closes it. It is one utterance: one `request_id`, its
`speech-marker`s, one `speak-complete` with `spoken` over all of its text. While it is
open:

- a sentence is cut, synthesised and played as soon as its end and the whitespace after
  it have come (an end at the very end of the text so far may still go on: `3.` of `3.14`,
  the first dot of `...`); the rest waits for more text or the close, which cuts it as a
  whole `speak`'s text is cut. Synthesis runs one sentence ahead, as for any;
- the text `speak` opens it with must have something a voice says, as any `speak`'s
  (`nothing_to_say` otherwise); what `append` brings may be anything — a space, half a
  word;
- a sentence whose text has not come is not due: `synthesis_timeout_ms` counts from
  when a sentence is complete and its turn has come, not while the line waits for text;
- an utterance nobody feeds is closed after `SPEECH_APPEND_TIMEOUT` (§5) without an
  `append`, as if its last text had come, and plays to its tail;
- utterances stay in `speak` order: one queued behind an open one waits for it to be
  closed and played out;
- `stop`, `barge_in_occurred` and `close` cut it as any (§2.4): its `speak-complete` comes
  then, with `spoken` so far, not at the close. An `append` to it after that is
  `not_open`, and nothing of its text is played: the feeder learns there to stop.

#### `append(session_id, request_id, text, more?)` → `{"ok": true}`

```json
{"session_id": "spk-3e9a10c4", "request_id": "utt-5c21d0e7", "text": "ень. Ва", "more": true}
```

`more: true` keeps the utterance open; absent or `false` closes it. A `request_id` that is
not open for more — closed by its last `append` or by its append timeout, cut, over, or
not of this session — is `not_open`. No WebSocket is needed for this pace: a model's
stream is tens of characters a second, and a call each is a few milliseconds.

### 2.3 `close(session_id)`

Ends the session: what is playing is cut at the next frame, what is queued is dropped,
synthesis in flight is abandoned (its request to the engine is cancelled). Every
request gets its `speak-complete` (cause `cancelled`), then `speechsynth.session-closed`
follows. Closing a closed
session is `{"ok": true}`, no second event.

A session nobody closes ends by itself after `SPEECH_IDLE_TIMEOUT` with nothing queued
or playing (reason `idle`), so a driver that died does not hold a slot for ever.

### 2.4 `stop(session_id)`, `barge_in_occurred(session_id)`

STOP and BARGE-IN-OCCURRED (RFC 6787 §8.7, §8.8). Both stop speaking and keep the session:
what is playing is cut at the next frame, what is queued is dropped, synthesis in flight is
abandoned — as `close` does, and every affected request gets its `speak-complete` in
`speak` order before the call returns `{"ok": true}`. The session's RTP stream goes on: a
`speak` after it plays on the same SSRC, sequence and timestamp continuing as over any gap
(§4). Stopping a quiet session is `{"ok": true}`.

They differ in the cause the cut requests report: `stop` is the driver's own word
(`cancelled`), `barge_in_occurred` says the other side started talking (`barge-in`) — what
§8.8 asks an MRCP client to send on the recogniser's START-OF-INPUT. And `barge_in_occurred`
cuts only the requests that let it: one whose `speak` set `kill_on_barge_in` false plays on
(queued, it plays in its turn) and its `speak-complete` carries `kept_on_barge_in: true`.
Order holds: a cuttable request queued *behind* a kept one is cut at once — its synthesis
abandoned, nothing of it played — but gets its `speak-complete` (`barge-in`, `spoken` empty)
in its turn, after the kept one's; the call returns once the requests ahead of the first
kept one have theirs. Speech does not stop on its own. A session cannot be closed
and opened again instead — the new one is another SSRC, and a device takes its `audio_in`
from the first SSRC only.

### 2.5 Error codes

| Code | When |
|---|---|
| `capacity` | the session limit is reached |
| `unknown_voice` | `voice_name` (of `open`, or of `speak`) is not `<engine>_<voice>` |
| `bad_target` | `to` is not `host:port`, or the host does not resolve |
| `unknown_session` | no such session, or it has closed |
| `unsupported_codec` | `codec` is not one this speech sends |
| `bad_argument` | an argument is out of range (`synthesis_timeout_ms` ≤ 0) |
| `nothing_to_say` | `speak`'s text has no letter or digit: nothing a voice says (§2.2) |
| `not_open` | `append` to an utterance not open for more: closed, cut, over, or not of this session (§2.2) |

## 3. Events

Stream `speech_events`. `data` is JSON; every event carries `session_id`.

| `ce_type` | When | `data` beyond `session_id` |
|---|---|---|
| `speechsynth.speech-marker` | a sentence of a request starts to go out | `request_id`, `text`, `rtp_timestamp`, `model`; `cached` |
| `speechsynth.speak-complete` | a request finished, was cut, or was dropped | `request_id`, `completion_cause`, `spoken`, `models`; `kept_on_barge_in` |
| `speechsynth.session-closed` | the session is over | `reason`: `closed` / `idle` / `failed` |

Guarantees:

- every `speak` that returned a `request_id` gets exactly one `speak-complete`, before the
  session's `session-closed`;
- every `open` that returned a `session_id` ends with exactly one `closed`, its last
  event;
- `speak-complete` events of one session come in `speak` order.
- a request's `speech-marker`s come before its `speak-complete`, one per sentence that
  started to go out.

### `speech-marker`

Where in the sound a sentence begins: speech cuts a request's text into sentences (after
`.` `!` `?` `…` and a space) and, as the first frame of each goes out, says so with that
frame's RTP timestamp (§4). A listener on the stream (a cascade relaying it, a device)
finds the sentence at that timestamp, by its own clock, not by when the event arrived:
the event and the sound travel apart. Between two markers lies one sentence; "heard up
to here" becomes "heard up to this sentence", exactly, and the place within it a guess
of the listener's. No marker for a sentence that never started.

- `model` — who said the sentence: the `x-litellm-model-id` header of the TTS answer
  (a LiteLLM router's deployment id, e.g. `line-zonos3`), else the model speech asked
  for (the voice's engine, `zonos3` of `zonos3_anna`). Sentences of one request can come
  from different deployments, so it is per sentence.
- `cached` — `true`, and present only then, when a cache in front of the engine answered
  from audio it had made before (`X-Cache: HIT`, as `engines/tts/cache` says it).

### `speak-complete`

What went out, not what was sent to TTS:

- `spoken` — the prefix of the text whose audio was sent, cut at a word boundary; a word
  more than half sent counts. Empty for an utterance dropped before it began.
- `completion_cause` — RFC 6787 §8.4.4: `normal` (000) only when the whole text was sent;
  `barge-in` (001) cut by `barge_in_occurred`; `error` (004) a piece failed to synthesise,
  was not synthesised within `synthesis_timeout_ms` (§2.2), or could not be sent; `cancelled` (007) cut by `stop` or by the session closing.

- `models` — the `model` of each sentence that started to go out, in sentence order:
  the markers' `model`s, one per marker. `[]` when nothing went out.
- `kept_on_barge_in` — `true`, and present only then, when `barge_in_occurred` came while
  the request was playing or queued and left it because its `speak` set
  `kill_on_barge_in` false (§2.4). The cause is whatever ended it after: `normal` when it
  played out, `cancelled` if a later `stop` or `close` cut it.

"Sent" is the honest limit of an ability that is not the device (the organ, the mouth on
the line): what left speech on RTP.
What the far end actually played is behind the device's buffer — tens of milliseconds
on one box or a LAN, more across the world. A driver that needs the wire's truth asks
the device, not speech.

A piece the engine failed to synthesise, or did not synthesise in time, ends the utterance there: cause `error`,
`spoken` up to it, and the session goes on with the next utterance.

## 4. Audio out

RTP over UDP to `to`, one stream (one SSRC) per session for its whole life.

| | This step | Later |
|---|---|---|
| Codec | `L16`, 48 kHz, mono, network byte order (RFC 3551), dynamic payload type 96 | `opus`, 48 kHz, payload type 111 — for a browser line or a long way |
| Frame | 20 ms = 960 samples = 1920 bytes per packet | 20 ms |

- Packets go at the pace of speech, one per 20 ms; speech holds the pace, so a device
  forwards what arrives and needs no queue of its own.
- Between utterances, and while waiting for text or synthesis, nothing is sent; the RTP
  timestamp still advances by the time that passed, so a gap is a gap, not a jump.
- Full band is speech's: it brings what the engine sends to 48 kHz. Narrowing to what a medium
  carries (8 kHz for a phone) is the device's job.

L16 at 48 kHz is 768 kbit/s per session — nothing on one box or a LAN. Opus is for
when that matters.

## 5. Limits and config

| Variable | Meaning |
|---|---|
| `TTS_URL` | an OpenAI-shaped audio base; default `http://litellm:4000/v1` |
| `TTS_KEY` | its bearer (a router's key); empty for an engine |
| `SPEECH_MAX_SESSIONS` | sessions at once; default 4 |
| `SPEECH_IDLE_TIMEOUT` | an idle session closes by itself; default `2m` |
| `SPEECH_SYNTHESIS_TIMEOUT` | a phrase's deadline when its `speak` names none (§2.2), and the only bound on synthesis here; a router's or a cache's in front of the engine must be longer; default `10s` |
| `SPEECH_APPEND_TIMEOUT` | how long a phrase that grows waits for its next `append` before it is closed (§2.2); default `10s` |
| `REDIS_ADDR` | where `speech_events` goes |
| `PORT` | MCP and `GET /health`; default 8080 |

speech opens no inbound port for audio: it only sends.

## 6. Open

- **Prosody assembly** moves to the engine once it streams (OpenAI's `stream_format`): then
  speech passes text deltas through and the gateway decides where pieces end. Until
  then speech cuts at sentence ends itself.

## 7. Vocabulary: MRCPv2

The verbs and events are MRCPv2's synthesizer resource (RFC 6787 §8, resource type
`speechsynth`); the ability that hosts it is named for the persona (`abilities/speaking`),
and `ce_source` carries that name. Where this contract leaves MRCP, on purpose:

- A stopped SPEAK still gets SPEAK-COMPLETE (`cancelled` / `barge-in`). MRCP sends none and
  lists the stopped ids in STOP's Active-Request-Id-List; a driver here needs `spoken` for
  every request, or its history disagrees with the call.
- BARGE-IN-OCCURRED decides per request. MRCP lets the active SPEAK decide for the whole
  queue (§8.8: a cuttable one goes and takes every queued SPEAK with it; a kept one makes
  the barge-in ignored). Here each request's own `kill_on_barge_in` holds: a cuttable phrase
  queued behind a kept one is cut too, a kept phrase queued behind a cut one still plays.
- `spoken` is text, cut at a word boundary. MRCP's own report of how far playback got is
  SPEECH-MARKER at SSML `<mark>`s (§8.13), which a driver would have to plant first.
- `append` and `speak`'s `more` have no MRCP verb behind them: a SPEAK carries its whole
  text. A phrase that grows is one request still, so it keeps one SPEAK-COMPLETE.
- Sessions are opened and closed over MCP (`open`, `close`), not as MRCP channels set up
  over SIP/SDP; `session-closed` has no MRCP event behind it.
