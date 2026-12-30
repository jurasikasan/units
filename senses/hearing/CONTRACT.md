# hearing — contract (C5)

Revision 20 (UNIT-291): a sender on `hearing_in` may say that it began to speak, before its
words are there (`start-of-input`, §4.2): the start is reported then, and its next words end
that input, with a beginning and an end of their own. Words without one are as before.
`recognize: []` (§2.1) is now nothing of the sound, for an ear that is told in words; before,
an empty list was the default. **Release it before whoever sends the new record**: an earlier
hearing refuses the pack (`400`).
Revision 19 (UNIT-277): a sender may say who it is on its RTP (§4.1), and is then the events'
`source` by that name, not by its SSRC. One that does not say is named as before.
Revision 18 (UNIT-263): so may the mark of the visit a state is told on, `visit` (§4.2).
Revision 17 (UNIT-258): a record on `hearing_in` may say it tells a state, `is_state`, passed
on in its recognition (§4.2).
Revision 16 (UNIT-245): a source that speaks only in utterances too short to measure gets one
voice from them together, marked `joined` (§3, Voice).
Revision 15 (UNIT-247): the `speech_language` of a live session can be changed or cleared,
`set_params` (§2.4), from the next utterance on.
Revision 14 (UNIT-210): how long one transcription may take is `HEARING_STT_TIMEOUT` (§5),
or the session's own `stt_timeout_ms` (§2.1): one hearing may serve a line that cannot wait
and a bench that can; past it the utterance is heard with `recognizer-error`.
Revision 13 (UNIT-178): a `sound` recogniser names the kinds of sound heard — speech, music,
a dog, traffic, a beep: AudioSet's classes, from a sound engine — in spans over windows
(§3, Sound); what a sound means for a call stays the consumer's.
Revision 12 (UNIT-177): a `voice` recogniser beside `speech` measures the voice of each
utterance speech reports — a speaker embedding from a voice engine, under the utterance's own
`request_id` and times (§3, Voice); what voices are alike, and who they are, stays the
consumer's.
Revision 11 (UNIT-170): a third recogniser, `tones`, hears the tones of a tone plan the
session gives (`tones_plan`, §2.1) — ringback, busy, SIT, a beep, fax — by frequency and
cadence; resource `tonerecog` (§3, Tones). §8: a start-of-input may name what was
recognised, when the recogniser knows it by then.
Revision 10 (UNIT-172): a `quality` recogniser, RTP loss and jitter per source (§3, Quality),
the first to tap `rtpin` instead of the samples (§8).
Revision 9 (UNIT-171): a `level` recogniser, silence and the line's level (§3, Level); §8 lets a
recogniser report spans and measurements both, told apart by `finding`.
Revision 8 (UNIT-174): a source that changes its payload type is followed, not dropped (§4.1):
PCMU and PCMA are told apart per packet; onto another clock the source starts over.
Revision 7 (UNIT-169): a second recogniser, `dtmf`, beside `speech`, chosen through `recognize`
(§2.1); its events are MRCP's DTMF recognizer's, `dtmfrecog.*` (§3); how a recogniser is
built, so the next ones follow it (§8).
Revision 6 (UNIT-138): words already heard come in as SenML on the session's `hearing_in`
(§4.2) and go out as hearing's own recognitions, `source` the sender's base name.
Revision 5 (UNIT-131): `open` may set the session's idle timeout, `0` for never (§2.1).
Revision 4 (UNIT-121): an ear hears every sender in it, each a source of its own (§4);
events name their `source`. Revision 3 (UNIT-49): the ear and the turn timings may be the session's own, asked for
at `open` (§2.1). Revision 2: MRCPv2's recognizer vocabulary (§7) — `speechrecog.*` events, `request_id`,
a completion cause instead of `ok`.

## 1. What it is

The sense of hearing: it takes in sound in real time and reports what it
recognised in it. Whoever drives it opens a session and gets an address; whatever sends
audio there — a phone line, a browser line, a recording played back — is listened to.

**Hearing is wider than speech.** Taking sound in is always on; what is recognised in
it is the driver's choice, made per session (`recognize`, §2.1): speech today, other
sounds — noise, music, a door, silence on a line — later, as recognisers of their own
next to it. This step has two:

- `speech` notices when someone starts speaking, collects what they say into
  utterances, has them transcribed and reports them. Its events are MRCPv2's speech
  recognizer's (resource `speechrecog`, RFC 6787 §9).
- `dtmf` hears the keys of a telephone keypad sent in the sound (in-band DTMF, ITU-T
  Q.23) and reports them in runs. Its events are MRCPv2's DTMF recognizer's (resource
  `dtmfrecog`), the same shape as speech's.
- `tones` hears the tones a session's tone plan names — ringback, busy, special
  information, a beep, fax — by their frequencies and cadence, and reports each with
  what was measured of it. Resource `tonerecog`, built as MRCP's recognizers are,
  though MRCP has none for tones.
- `level` measures the sound's level and reports silence on it: when a silence began and
  ended, and the level over every interval (resource `levelrecog`). Facts only: what a
  silence means is the driver's.
- `quality` measures the way the sound came rather than the sound: per source, the RTP
  packets received, lost, late, reordered and duplicated, and the interarrival jitter
  (resource `qualityrecog`).
- `voice` measures the voice of each utterance `speech` reports: a speaker embedding, a
  vector close for two utterances of one voice and far for two voices (resource
  `voicerecog`). It rides on speech, so it is asked for beside it. Whether two voices are
  one person, and what is remembered of a voice, is the consumer's.
- `sound` names the kinds of sound heard — speech, music, a dog, traffic, a beep — from
  a sound engine's classes over windows of the sound, and reports each class heard in
  consecutive windows as a span (resource `soundrecog`). That music is a radio and the
  call was answered by one is the consumer's to say.

Each recogniser is a resource of its own, as MRCP has `dtmfrecog` beside `speechrecog`,
instead of bending another's events; how one is built is §8.

- **Tools** over MCP, through mcp-hub under the server name `hearing`: `open`, `close`.
- **Audio** comes in as RTP to the session's `audio_in` (§4.1). hearing does not know what
  sends it.
- **Words already heard** — a line that transcribes itself, a device with an ear of its
  own — come in as SenML to the session's `hearing_in` (§4.2) and are reported as
  hearing's own recognitions, so what was recognised is always said by the sense, never
  by whoever forwarded it.
- **Events** on the Redis stream `hearing_events`, in the envelope of
  [`contracts/events.md`](../../contracts/events.md).
  `ce_source` is `/senses/hearing` (the sense), `ce_type` is the MRCP resource's
  (`speechrecog.*`, `dtmfrecog.*`), `ce_subject` is the `session_id`.
- **Transcription** is an STT engine's, through OpenAI's `POST /v1/audio/transcriptions`
  — a router (LiteLLM) or one engine at `STT_URL` — the ear's inner part, as TTS is
  speech's. **A voice's embedding** is a voice engine's ([`engines/voice/sherpa`](../../engines/voice/sherpa/)),
  `POST /v1/audio/embeddings` at `VOICE_URL`, shaped as OpenAI's transcriptions and
  answered as its embeddings. **Sound classes** are a sound engine's
  ([`engines/sound/sherpa`](../../engines/sound/sherpa/)), `POST /v1/audio/classifications` at
  `SOUND_URL`. **Voice activity** is a VAD engine's ([`engines/vad/silero`](../../engines/vad/silero/)), or an energy detector in process.

**How senses and abilities meet devices**, the same rule as speech and phone: the organ is
the device at the far end (a microphone, a line), the RTP between them is the nerve; a
receiver names an address, a sender is told where to send. hearing receives, so `open` returns where to
send; a line sends, so it is told (phone `listen`, revision 3).

### What it does not do

- does not know devices: no SIP, no WebRTC; it takes RTP in the formats of §4;
- does not decide anything about what it heard: whether someone interrupted, whether a
  turn is over, whether to answer — that is the driver's. hearing reports when speech
  started and what was said;
- does not hear itself: no echo cancellation in this step. On a phone line the two
  directions are separate, so speech's audio does not come back except as the far
  end's acoustic echo. Suppressing our own voice needs a reference from speech — §6;
- does not lift quiet speech before voice activity: speech hears what the VAD engine
  hears. Silero is recurrent and keeps one state per source for the session, so a low,
  quiet voice in the telephone band (below about −30 dBFS) after a long stretch of
  louder sound can go unheard — no `start-of-input` where sound still labels Speech.
  A level normaliser in front of the VAD would catch it, but it would also lift the far
  end's echo of our own voice into barge-ins while there is no echo cancellation, so it
  is not done (UNIT-194; `showcase/probe/quiet_voice.py` reproduces it);
- does not hide a failing VAD: a window the engine cannot judge counts as silence, and
  the first such window and the recovery are logged with the engine's error and how
  much was heard as silence;
- does not keep audio: nothing is recorded or stored.

## 2. Tools

Errors are MCP tool errors whose text starts with a code from §2.3.

### 2.1 `open(recognize?, speech_language?, stt_model?, stt_prompt?, stt_timeout_ms?, onset_ms?, merge_window_ms?, preroll_ms?, idle_timeout_ms?, dtmf_interdigit_ms?, dtmf_term_char?, tones_plan?, level_silence_dbfs?, level_silence_ms?, level_interval_ms?, quality_interval_ms?, sound_window_ms?, sound_min_score?)` → `session_id`, `audio_in`, `hearing_in`

| Argument | Required | Meaning |
|---|---|---|
| `recognize` | no | what to recognise in the sound: a list of `speech`, `dtmf`, `tones`, `level`, `quality`, `voice` and `sound`, in any order (`["speech", "dtmf"]`); absent, `["speech"]`; `[]`, nothing: the sound is taken and not listened to, no VAD and no STT is asked, and only what comes on `hearing_in` is heard (§4.2), which any session takes. A recogniser not in it is never made: a session that asked for speech only pays nothing for keys and asks no voice engine, one that asked for keys only asks no VAD and no STT. `voice` measures speech's utterances, so it comes with `speech` or is `bad_argument` |
| `speech_language` | no | the session's language, ISO 639-1 (`ru`) — MRCP Speech-Language (§9.4.24). Passed to STT with every utterance as a hint; empty lets STT guess. `set_params` (§2.4) changes it while the session lives. Reported as `language` of words that came on `hearing_in`. What goes in it is the opener's business: the number called, the subject, a constant |
| `stt_model` | no | the ear: OpenAI's `model` for this session's transcriptions (a router's group, an engine's name); default `STT_MODEL` |
| `stt_prompt` | no | OpenAI's `prompt`, sent with every utterance: words to expect, a style; default none |
| `stt_timeout_ms` | no | this session's `HEARING_STT_TIMEOUT`: how long one transcription may take before the utterance is heard with `recognizer-error`; above zero; default the deployment's |
| `onset_ms` | no | this session's `HEARING_ONSET` (§3); default the deployment's |
| `merge_window_ms` | no | this session's `HEARING_MERGE_WINDOW`: the pause that ends an utterance; default the deployment's |
| `preroll_ms` | no | this session's `HEARING_PREROLL`; `0` is none; default the deployment's |
| `idle_timeout_ms` | no | this session's `HEARING_IDLE_TIMEOUT`: how long without a packet or a pack closes it; `0` is never — silence is heard, the ear stays where it is until `close`; default the deployment's |
| `dtmf_interdigit_ms` | no | with `dtmf`: this session's `HEARING_DTMF_INTERDIGIT` — a pause this long after a key with no next key completes the run (§3, DTMF); MRCP's Dtmf-Interdigit-Timeout; default the deployment's |
| `dtmf_term_char` | no | with `dtmf`: one key (`0`–`9`, `*`, `#`, `A`–`D`) that completes the run as soon as its tone ends, the key itself the run's last; MRCP's Dtmf-Term-Char; default none |
| `tones_plan` | with `tones`, unless the deployment sets `HEARING_TONES_PLAN` | the tones to know (§3, Tones): the name of a plan hearing ships (`"eu"`, `"na"`), or a plan object of the session's own. A detector knows no tone of its own: `tones` with neither is `bad_argument` |
| `level_silence_dbfs` | no | with `level`: this session's `HEARING_LEVEL_SILENCE_DBFS` — sound below this level, in dBFS, is silence (§3, Level); below zero; default the deployment's |
| `level_silence_ms` | no | with `level`: this session's `HEARING_LEVEL_SILENCE` — a silence is reported once it has lasted this long; default the deployment's |
| `level_interval_ms` | no | with `level`: this session's `HEARING_LEVEL_INTERVAL` — the level is reported over windows this long; default the deployment's |
| `quality_interval_ms` | no | with `quality`: this session's `HEARING_QUALITY_INTERVAL` — a source's figures are reported this often while its packets come (§3, Quality); default the deployment's |
| `sound_window_ms` | no | with `sound`: this session's `HEARING_SOUND_WINDOW` — the sound is classified in windows this long (§3, Sound), 500 to 30000; default the deployment's |
| `sound_min_score` | no | with `sound`: this session's `HEARING_SOUND_MIN_SCORE` — a class scoring less in a window is not in it, above 0 up to 1; default the deployment's |

Who picked the ear and the timings — a person in a page, a subject's preferences, a
call's protocol (OpenAI Realtime's `audio.input.transcription` and `turn_detection`) — is
the opener's business; hearing only holds each session to its own. A recogniser's own
arguments are named for it (`dtmf_…`); one given without that recogniser in `recognize`
is `bad_argument`, so a forgotten `"dtmf"` does not open a session deaf to keys. Speech's
arguments predate that rule and keep their names; a session without speech ignores them.
A `dtmf_term_char` that is not one key is `bad_argument`; so is a `tones_plan` that names no
shipped plan or is not a plan (the error says what is wrong with it), and a
`level_silence_dbfs` above zero (`0` keeps the deployment's). A timing below zero
is `bad_argument`; zero (or absent) keeps the deployment's, except `preroll_ms`, where `0`
means none, and `idle_timeout_ms`, where `0` means never; `stt_timeout_ms` must be above zero,
`0` is `bad_argument` too. An ear that is always there — a
body's, in the air — is opened with `idle_timeout_ms: 0`: with nobody speaking it would
otherwise close every `HEARING_IDLE_TIMEOUT` and come back at another address.

```json
{"recognize": ["speech"], "speech_language": "ru"}
```
```json
{"session_id": "hr-7d02c1aa", "audio_in": "hearing:44017", "hearing_in": "http://hearing:8080/in/hr-7d02c1aa"}
```

From now until `close`, RTP sent to `audio_in` is listened to, and SenML packs posted to
`hearing_in` are taken (§4.2). `hearing_in` is `{HEARING_IN_URL}/in/{session_id}`. Over the session limit, or
with no free port in the `audio_in` range, `open` fails at once with `capacity`.

### 2.2 `close(session_id)`

Stops listening and frees `audio_in`; `hearing_in` answers `410` from now on. Speech that is in progress is cut: if a
`start-of-input` was reported, its `recognition-complete` follows with what there is (on
`hearing_in`, no words: `no-match`); a run
of keys is completed with the keys heard so far. Then
`speechrecog.session-closed`. Closing a closed session is `{"ok": true}`, no second event.

A session that receives no packets and no packs for its idle timeout (`idle_timeout_ms`, or
`HEARING_IDLE_TIMEOUT`) closes by itself (reason `idle`); one opened with `0` never does.
Its sources still leave it after `HEARING_IDLE_TIMEOUT` of silence each (§4).

### 2.3 Error codes

| Code | When |
|---|---|
| `capacity` | the session limit is reached, or no port in the `audio_in` range is free |
| `unsupported_recognizer` | `recognize` names something hearing cannot recognise |
| `unknown_session` | no such session (`close` of an id hearing never gave; `set_params` of one that is not open) |
| `bad_argument` | `set_params` without `speech_language`; a timing below zero; a recogniser's argument without the recogniser; a `dtmf_term_char` that is not one key; `tones` without a plan, or a `tones_plan` that is none; a `level_silence_dbfs` above zero; `voice` without `speech`; a `sound_window_ms` outside 500–30000 or a `sound_min_score` outside 0–1 |

### 2.4 `set_params(session_id, speech_language)` → `{"ok": true}`

Changes a live session (MRCP's SET-PARAMS, RFC 6787 §6.1.1). One parameter today:

- `speech_language` — as `open`'s; `""` clears it, and STT guesses. Required: a call that
  changes nothing is `bad_argument`.

It holds **from the next utterance on**. An utterance that has begun, reported or not, goes
to STT in the language the session had when it began; one that reaches
`HEARING_MAX_UTTERANCE` ends there, and what follows is the next. Words that come on
`hearing_in` carry the language the session has when they come, or when their sender said it began. The `session_id`,
`audio_in`, `hearing_in`, the sources and the events stay as they were; no event says it
changed, since the caller knows. A session that is not open is `unknown_session`.

```json
{"session_id": "hr-7d02c1aa", "speech_language": "en"}
```

When the speaker changed language is the caller's to decide, and `language` in
`recognition-complete` will not tell it: an STT given a hint answers with the hint, and
may translate into it.

## 3. Events

Stream `hearing_events`. `data` is JSON; every event carries `session_id`.

| `ce_type` | When | `data` beyond `session_id` |
|---|---|---|
| `speechrecog.start-of-input` | speech has gone on for `HEARING_ONSET`; or a shorter burst was transcribed to words (then late, with its `recognition-complete`, see Short); or words came on `hearing_in` (with their `recognition-complete`, §4.2) | `request_id`, `source`, `input_type` (`speech`), `started_at` |
| `speechrecog.recognition-complete` | the speaker stopped for `HEARING_MERGE_WINDOW`, or the session ended, or the utterance reached `HEARING_MAX_UTTERANCE`, or its source left the session; or words came on `hearing_in` | `request_id`, `source`, `completion_cause`, `input_type` (`speech`), `text`, `language`, `model` (transcribed; asked for, on `recognizer-error`), `error` (on `recognizer-error`), `started_at`, `ended_at` |
| `dtmfrecog.start-of-input` | with `dtmf`: the first key of a run has sounded for the minimum tone length | `request_id`, `source`, `input_type` (`dtmf`), `started_at` |
| `dtmfrecog.recognition-complete` | the run is complete: no next key began `HEARING_DTMF_INTERDIGIT` after the last one ended, or the session's `dtmf_term_char` ended, or the session ended, or its source left it | `request_id`, `source`, `completion_cause` (`success`), `input_type` (`dtmf`), `digits`, `started_at`, `ended_at` |
| `tonerecog.start-of-input` | with `tones`: a tone of the plan has been recognised — its cadence heard (§3, Tones) | `request_id`, `source`, `input_type` (`tones`), `tone`, `started_at` |
| `tonerecog.recognition-complete` | the tone has ended: its cadence broke, its silence ran past the plan's, or its source left, or the session ended | `request_id`, `source`, `completion_cause` (`success`), `input_type` (`tones`), `tone`, `cadence`, `cycles`, `started_at`, `ended_at` |
| `levelrecog.start-of-input` | with `level`: a silence has lasted `HEARING_LEVEL_SILENCE` | `request_id`, `source`, `input_type` (`level`), `finding` (`silence`), `started_at` |
| `levelrecog.recognition-complete` | with `level`: the silence is over (`finding: silence`, the start's `request_id`); or a level window has passed (`finding: level`, a `request_id` of its own and no start) | `request_id`, `source`, `completion_cause` (`success`), `input_type` (`level`), `finding`, `level_dbfs`, `peak_dbfs`, `started_at`, `ended_at` |
| `qualityrecog.recognition-complete` | with `quality`: `HEARING_QUALITY_INTERVAL` of arrivals has passed since the source's last report; or the source left the session, or the session ended (`final: true`). No `start-of-input` | `request_id`, `source`, `completion_cause` (`success`), `input_type` (`quality`), `final`, `received`, `expected`, `lost`, `late`, `reordered`, `duplicated`, `jitter_ms`, `started_at`, `ended_at` |
| `voicerecog.recognition-complete` | with `voice`: speech reported an utterance (§3, Voice); or its short utterances together were enough to measure (`joined`). No `start-of-input` | `request_id` (the utterance's; its own with `joined`), `source`, `completion_cause` (`success` / `no-match` / `recognizer-error`), `input_type` (`voice`), `model`, `dim`, `embedding`, `error` (on `recognizer-error`), `joined`, `speech_ms` (only on a joined one), `started_at`, `ended_at` (the utterance's; the first one's start and the last one's end with `joined`) |
| `soundrecog.start-of-input` | with `sound`: a window classified with a class at or over the threshold that the window before did not have (§3, Sound) | `request_id`, `source`, `input_type` (`sound`), `sound`, `score`, `started_at` |
| `soundrecog.recognition-complete` | the class's span is over: a window came without it, or after a gap, or the sender went quiet for a window, or its source left, or the session ended | `request_id`, `source`, `completion_cause` (`success`), `input_type` (`sound`), `sound`, `score`, `peak_score`, `windows`, `model`, `started_at`, `ended_at` |
| `speechrecog.session-closed` | the session is over, whatever it recognised | `reason`: `closed` / `idle` / `failed` |

`source` is the sender the utterance came from (§4): its RTP SSRC as 8 lowercase hex
digits (`000a11ce`). It is the sender's own name for its stream (RFC 3550), not one
hearing makes up, so whoever knows a sender's SSRC can tell its utterances, and it stays
the same as long as the sender keeps its stream — one that goes quiet past
`HEARING_IDLE_TIMEOUT` and comes back under the same SSRC is the same `source`. A mouth
that reopens its stream comes back under another SSRC, so another `source`. Words that
came on `hearing_in` carry the sender's SenML base name instead (`urn:dev:line7:`, §4.2):
the sender's own name again, and never 8 hex digits, since it ends in a separator.
A sender on `audio_in` that says who it is (§4.1, Named) is that name too
(`urn:body:mira:`), whatever its SSRC: seen or worded elsewhere under the same name, it is
the same source to whoever reads both.

`speechrecog.session-closed` is the session's, not speech's: a session that recognises
only keys ends with it too. It kept its name when the second recogniser came, so a reader
that waits for it waits for one type whatever was asked; a `dtmfrecog.session-closed`
would make two ends of one session.

Guarantees:

- every `start-of-input` is followed by exactly one `recognition-complete` of the same
  resource with the same `request_id`, before the session's `session-closed`;
- utterances of one source (one sender, §4.1) do not overlap and come in order, and so do runs of keys;
  utterances of different sources of a session may overlap, and their events interleave;
  so may one source's utterance, its run of keys and its tones: each resource's events
  are in order, and a transcription in flight never holds back a key or a tone; two tones
  of one source overlap only when the plan has two that fit the same sound;
- every `open` ends with exactly one `session-closed`, its last event.

### What the timings mean

- **Onset.** A burst shorter than `HEARING_ONSET` (a cough, a click) raises no early
  `start-of-input`: nothing a driver could take for an interruption. `start-of-input` comes `HEARING_ONSET` after the speech began, and
  `started_at` is when it began. It is the earliest signal a driver gets — the one to
  build barge-in on. Whether a start interrupts anything is the driver's call.
- **Short.** A burst under `HEARING_ONSET` may still be a word: some voices say «Да.»
  in 128 ms of what the detector calls speech. With `HEARING_SHORT=transcribe` (the
  default) such a burst, once a pause of `HEARING_MERGE_WINDOW` closes it, goes to STT;
  if words come back it is an utterance like any other, and its `start-of-input` and
  `recognition-complete` go out together, after the word. That `start-of-input` is
  late on purpose: the onset still decides how early a start may be reported, so a
  cough never interrupts anything. An empty transcription, or a failed one, reports
  nothing; so does text longer than that much speech can carry — more than 50 letters
  per second of `HEARING_ONSET`, 10 at 200 ms. Whisper answers some such clips with a
  sentence from its training («Субтитры сделал DimaTorzok»), as confident as a real
  word, so only its length gives it away. `HEARING_SHORT=drop` keeps the earlier rule: under the onset is no speech.
- **Merge.** A pause shorter than `HEARING_MERGE_WINDOW` does not end an utterance:
  "I'd like… uh… to order" is one. The utterance ends `HEARING_MERGE_WINDOW` after the
  last speech; `ended_at` is when the last speech ended, not when the event went out.
  A sender that stops sending after it spoke (silence suppressed, a mouth quiet
  between phrases) gives no silence to measure: no packet at all for
  `HEARING_MERGE_WINDOW`, by the clock, ends the utterance the same way.
- **Pre-roll.** The detector rises late on an onset consonant ("Как" of «Как тебя
  зовут?»), so what went to STT used to start after the word had. The last
  `HEARING_PREROLL` of audio before the first speech window goes to STT with the
  utterance. `started_at` stays where speech was detected — the pre-roll is padding
  for the transcriber, not speech the detector heard — so STT's audio starts up to
  `HEARING_PREROLL` before `started_at`. A pre-roll never reaches back into the
  previous utterance: it is gathered only while no utterance is open.
- **Cut.** An utterance that reaches `HEARING_MAX_UTTERANCE` is closed and transcribed
  there; if speech goes on, a new `start-of-input` follows at once.

### DTMF

The `dtmf` recogniser listens for the keypad's tones in the sound itself (in-band): one
of four low frequencies (697, 770, 852, 941 Hz) with one of four high ones (1209, 1336,
1477, 1633 Hz), sixteen keys. A key sent out of band (RFC 4733 telephone-events) never
reaches hearing: the line that carries the call drops those packets or turns them into
its own events.

- **A key** is heard when both of its tones are there for at least 40 ms, each at least
  -38 dBFS, the high one no more than 4 dB above the low one and the low one no more
  than 8 dB above the high one (twist: a line loses highs), each clearly the strongest of
  its group, the two together most of the sound, and neither with a second harmonic. A
  voice has harmonics, and many of them; so speech, even a voice whose harmonics fall on
  a row and a column, is no key (talk-off). A tone of 20 ms or less is never a key, one
  of 40 ms always is.
- **The same key twice** needs a pause between: 40 ms always parts two presses, a dropout
  of 20 ms or less inside a tone never does.
- **A run** is the keys of one source with less than `HEARING_DTMF_INTERDIGIT` (or the
  session's `dtmf_interdigit_ms`) between one key's end and the next one's start. Its
  `start-of-input` goes out when its first key is heard, so a driver may stop a prompt at
  the first key; its `recognition-complete` carries the keys in order in `digits`
  (`"1234#"`). A run is complete when that pause passes — on the RTP timeline while
  packets come, by the clock when the sender stops sending — or when the session's
  `dtmf_term_char` ends (the key is the run's last), or when its source leaves or the
  session ends. A driver that wants every key on its own sets a short `dtmf_interdigit_ms`.
- **Times** — `started_at` is when the run's first tone began, `ended_at` when its last
  tone ended, both on the RTP timeline as speech's are, to within 10 ms.
- `completion_cause` is `success`: a run is only ever made of keys heard.

The keys are found in the 16 kHz sound every payload type is brought to (§4.1), the same
stream the speech detector gets: written once, it hears PCMU, PCMA and L16 alike, and the
keypad's band and its second harmonics (up to 3.3 kHz) are well inside it.

### Tones

The `tones` recogniser hears the tones of the session's **tone plan**: a tone is a name,
its frequencies and its cadence, given as data. What a tone *means* for a call — that
ringback heard after the answer is a fake one, that busy means the route failed — is the
consumer's; hearing reports which tone of the plan it heard, when, and what it measured.

**A plan** (`tones_plan`, a JSON object; the shipped ones are files of the same shape):

```json
{"plan": "eu", "hz_tolerance": 15, "tones": [
  {"name": "busy", "cadence": [{"hz": [425], "on_ms": [350, 650], "off_ms": [350, 650]}]},
  {"name": "sit", "once": true, "hz_tolerance": 50, "cadence": [
    {"hz": [950], "on_ms": [230, 420], "off_ms": [0, 100]},
    {"hz": [1400], "on_ms": [230, 420], "off_ms": [0, 100]},
    {"hz": [1800], "on_ms": [230, 420]}]},
  {"name": "dial", "cadence": [{"hz": [425], "on_ms": [3000, 0]}]}]}
```

- A tone's `cadence` is its steps in order. A step is one frequency or two sounding
  together (`hz`, 100–3900 Hz), sounding for `on_ms`, then silent for `off_ms`, each
  `[min, max]` in milliseconds. The steps repeat, unless the tone is `once`.
- `hz_tolerance` is how far (Hz, either side, at most 200) a frequency may be off: the
  tone's own, or the plan's. There is no default: a plan says it.
- A max of `0` is no bound, in two places only: the `on_ms` of a **continuous** tone (one
  step, no `off_ms`: a dial tone), and the `off_ms` after a `once` tone's last step (only
  its min counts: that much silence must follow, as after a beep).
- A repeating tone needs `off_ms` on every step; a `once` tone's last step may have none.
  An `on_ms` min under 40 ms, two frequencies of a step within twice the tolerance, a
  name given twice, an unknown field: the plan is refused, with the reason.
- `plan` and `about` (on the plan and on a tone) are for readers; the plan's name is not
  reported.

**Shipped plans** (`tone_plans/` in the unit):

| Plan | Tones |
|---|---|
| `eu` — generic European, CEPT values of ITU-T E.180 | `ringback` 425 Hz 1 s on / 4 s off; `busy` 425 Hz 0.5/0.5; `congestion` 425 Hz 0.25/0.25 or 0.2/0.3; `dial` 425 Hz continuous; `sit` 950/1400/1800 Hz, 330 ms steps (±50 Hz, which takes in the North American 913.8/1370.6/1776.7); `beep` ~1000 Hz then silence; `fax-cng` 1100 Hz 0.5/3; `fax-ced` 2100 Hz |
| `na` — North American, the precise tone plan | `ringback` 440+480 Hz 2/4 s; `busy` 480+620 Hz 0.5/0.5; `reorder` 480+620 Hz 0.25/0.25; `dial` 350+440 Hz continuous; `sit` 913.8 or 985.2 / 1370.6 or 1428.5 / 1776.7 Hz, 274 or 380 ms steps; `beep`; `fax-cng`; `fax-ced` |

The ranges in them are wide enough for the national variants and a line's timing; a
session that needs one country's exact plan passes it.

**How a tone is heard.**

- The detector looks only at the plan's frequencies: a bank of Goertzel filters across
  each frequency's tolerance, on 64 ms Hann-windowed blocks every 10 ms. A block holds a
  tone when one frequency, or two that are a pair of the plan, hold at least 85% of its
  energy, each at least about -47 dBFS, a pair within 10 dB of each other, and neither has
  anything an octave below or above it within 20 dB: a tone is a sine, a voice is a pulse
  train whose harmonics have neighbours. Edges are told by each 10 ms frame's energy,
  so on and off are measured to within about 10 ms.
- A dropout of up to 60 ms (a lost packet is 20 ms) does not part a burst.
- A pair whose weaker tone hovers about 10 dB under the other, so that blocks hold now
  the pair, now its stronger tone alone, is one burst, not pieces: a block of one
  frequency of a pair continues the pair's burst, and the pair continues a burst of one
  of its frequencies. The burst is the pair once three of its blocks (or all) were.
- **A repeating tone is recognised once its cadence has been heard**: every step's on
  and off within range, and its first step again (on, off, on for busy). One burst is no
  cadence, and a vowel that happens to be steady is no busy tone. `start-of-input` then
  goes out, `started_at` reaching back to the first burst: European busy is named about
  1.5 s after it began, ringback about 6 s.
- **A `once` tone** (SIT, a beep) is recognised when its last step ends and the silence
  the plan asks after it has passed; its `start-of-input` and `recognition-complete` go
  out together.
- **A continuous tone** is recognised once it has sounded its `on_ms` min, and is
  complete when it stops.
- **A recognised tone ends** when a burst does not fit the next step, when the silence
  after a step runs past its `off_ms` max (on the RTP timeline while packets come, by the
  clock when the sender stops sending), or when the source leaves or the session ends.
- Every tone of the plan is followed at once; a plan whose tones overlap gets each that
  fits reported. What fits no tone of the plan — another frequency, another cadence — is
  not reported: the detector looks only where the plan says, so it has no "unknown" tone
  to tell of. A consumer that wants to know of a tone puts it in the plan.

**What is reported.** `tone` is the plan's name for it. On `recognition-complete`,
`cadence` is what was measured of each step of the plan's cadence, averaged over every
time it was heard: `{"hz": [425.1], "on_ms": 498, "off_ms": 502}`, frequencies to 0.1 Hz;
`off_ms` is absent where no off of that step was heard between two bursts (the tone
ended there, or the step has none). `cycles` is how many times the whole cadence was
heard. `started_at` is when the first burst began, `ended_at` when the last one ended.
`completion_cause` is `success`: a tone is only reported once heard.

### Level

The `level` recogniser reads each source's 16 kHz sound in blocks of 20 ms. Levels are
dBFS, to 0.1 dB: `0` is a full-scale square wave, a full-scale sine is `-3`, and `-96` is
the floor — digital silence, or nothing sent at all, which has no level in decibels.

- **Silence.** A block whose RMS level is below `HEARING_LEVEL_SILENCE_DBFS` (the session's
  `level_silence_dbfs`) is silent; so is a stretch of the RTP timeline with no packets (a
  sender suppressing silence) and, by the clock, a sender that stopped sending. A silence
  that has lasted `HEARING_LEVEL_SILENCE` (`level_silence_ms`) is reported:
  `levelrecog.start-of-input`, `started_at` where it began. The first block at or above the
  threshold ends it: `levelrecog.recognition-complete` with the same `request_id`,
  `finding: silence`, `ended_at` where the sound came back, and in `level_dbfs` and
  `peak_dbfs` the silence's own level — the line's noise floor. A silence shorter than that
  is nothing. One still open when its source leaves or the session ends is completed there.
  One block above the threshold ends a silence: the recogniser says when there was sound,
  not whether it mattered.
- **Level.** Every `HEARING_LEVEL_INTERVAL` (`level_interval_ms`) of a source's timeline,
  from its first sample, a `levelrecog.recognition-complete` with `finding: level`, a
  `request_id` of its own and no `start-of-input`: `started_at` and `ended_at` the window,
  `level_dbfs` the RMS level of what was heard in it, `peak_dbfs` its loudest sample. It
  goes out once the timeline (or, for a sender that stopped, the clock) has passed the
  window; the last, partial window when the source leaves or the session ends. A window in
  which nothing at all was heard is not reported.
- **Cadence.** So a source reports at most one level per interval and two events per
  silence, whatever the sound does: the windows are the summary, the silence events the
  changes of state, and nothing goes out per block.
- **Facts only.** Whether a silence is dead air, one-way audio, a hold or a pause for
  breath is the driver's to decide, and so is what a level says about the line.

### Quality

The `quality` recogniser does not listen: it counts the RTP packets of each source as they
came, taken from `rtpin` before decoding, every packet of the source's SSRC whatever
became of it (§8). The figures are counted from the source's first packet:

- `received` — every packet that arrived, a duplicate's copies and late ones included,
  as RFC 3550 counts them;
- `expected` — the highest sequence number seen, extended past the 16-bit wrap, less the
  first one, plus one (RFC 3550 §6.4.1);
- `lost` — expected packets that have not arrived; never below zero. A packet still on
  its way when a report goes out counts as lost in it and not in the next. One that
  comes after its place was played is not lost but late;
- `late` — arrived after its place was played out: the jitter buffer (§4.1) had moved
  past it, so what was heard there was silence;
- `reordered` — arrived after a packet with a higher sequence number; every late packet
  is reordered too;
- `duplicated` — a copy of a sequence number that had arrived already, told within the
  last 4096;
- `jitter_ms` — RFC 3550's interarrival jitter (§6.4.1, A.8), J += (|D| − J)/16 over
  consecutively arrived packets, D the difference of their transit times with each RTP
  timestamp read on its own payload type's clock, in milliseconds to the microsecond.
  Packets that are not sound (a telephone-event, comfort noise) are counted but not in
  the jitter, and a change of clock (§4.1) starts the differences over.

`started_at` is the source's first packet's arrival and `ended_at` its latest one's, both
on hearing's clock: what is measured is the arrival, so these times are not the RTP
timeline the other recognisers' are. A report goes out once `HEARING_QUALITY_INTERVAL`
(the session's `quality_interval_ms`) of arrivals has passed since the last one — so a
source that sends nothing reports nothing new — and a final one, `final: true`, when the
source leaves the session or the session ends. Each report has a `request_id` of its own
and no `start-of-input`: a measurement, as §8 allows. What the figures say about a route
is the driver's.

### Voice

The `voice` recogniser measures the voice of every utterance its source's `speech`
recogniser reports, and nothing else: it hears no samples of its own, and speech's rules
(onset, merge, short, cut) say what an utterance is.

- **One event per utterance**, `voicerecog.recognition-complete`, with the utterance's own
  `request_id`, `source`, `started_at` and `ended_at`, so a consumer joins it to
  `speechrecog.recognition-complete` by `request_id`. It has no `start-of-input`: it is a
  measurement of a span already found (§8). The two go out on emitters of their own and may
  come in either order; an embedding never holds back a transcription.
- **What is measured** is the audio that went to STT, pre-roll included: the voice
  engine (`VOICE_URL`, `POST /audio/embeddings`, a 16 kHz WAV as `file`, `VOICE_MODEL` as
  `model`) answers a vector. `embedding` is it as the engine gave it (length 1 from
  `engines/voice/sherpa`, so a cosine is a dot product), `dim` its length, `model` the
  model the engine names in its answer: embeddings of two models are not comparable, and a
  consumer that keeps them keeps the model too.
- **Too short to measure.** An utterance shorter than `HEARING_VOICE_MIN` (`ended_at` less
  `started_at`; default 1 s) is not sent: `completion_cause: no-match`, no `embedding`,
  `model` or `dim`. A second is about what a speaker embedding needs to say anything of a
  voice.
- **Joined.** A caller may say nothing but short phrases ("Ало?", "Да.", "Кой е?"), and no
  one of them can be measured. So a source's utterances under `HEARING_VOICE_MIN` that speech
  reported are kept, their speech alone (no pre-roll, no pause after), and once they make
  `HEARING_VOICE_JOINED_MIN` together (default 2 s) they are measured as one: a
  `voicerecog.recognition-complete` more, right after the last one's own `no-match`, with a
  `request_id` of its own, `joined` — the `request_id`s of the utterances in it, in order —
  and `speech_ms`, how much speech they made. **Once per source**, and only while no
  utterance of it was long enough to be measured on its own; what is short after that stays
  `no-match`. A failed engine is a `recognizer-error` with `joined`, asked again with the
  source's next short utterance. A source that leaves before it said enough gets none.
  Two people who spoke on one source are in one joined voice: `joined` is there so a
  consumer can weigh it. The 2 s are measured (2026-12-22, eight of zonos3's voices, short
  phrases at 8 kHz, other phrases on each side, `engines/voice/sherpa`): telling one voice
  from two went wrong in about 7% of pairs at 1 s joined, 2% at 1.5–2 s, none at 3 s.
- **A short word** (§3, Short) is measured when speech reports it — words came back — and
  not otherwise; under `HEARING_VOICE_MIN` it is a `no-match` like any short utterance.
- **The engine failed** (unreachable, 5xx, no vector): `completion_cause: recognizer-error`,
  no `embedding`; `error` says what failed (one line, at most 200 characters, as speech's
  `error` in §3, `recognition-complete`) and `model` is the model asked for (`VOICE_MODEL`). The utterance happened either way, and its words are reported as usual.
- **Words that came on `hearing_in`** (§4.2) have no audio, so no voice.
- **Facts only.** What distance means "the same person", what a voice is remembered as,
  across calls or not, is the consumer's: hearing keeps no voice, only the sound of short
  utterances until they are measured together or their source leaves.

### Sound

The `sound` recogniser names the kinds of sound in each source's 16 kHz sound, as a sound
engine classifies them: the engine's classes, AudioSet's 527 from
`engines/sound/sherpa` — `Speech`, `Music`, `Dog`, `Traffic noise, roadway noise`,
`Television`, `Beep, bleep`, `Silence`, and the rest, broad and narrow both (`Animal` and
`Dog` together).

- **Windows.** The source's timeline is cut into windows of `HEARING_SOUND_WINDOW` (the
  session's `sound_window_ms`; default 2 s) from its first sample, each sent to the engine
  as it fills (`SOUND_URL`, `POST /audio/classifications`, a WAV as `file`, `SOUND_MODEL`
  as `model`, `top_k`). A tagger trained on 10 s clips wavers on 1 s windows and settles
  on 2. A stretch with no packets ends the window being filled, and so does a sender gone
  quiet by the clock for a window, the source leaving and the session ending: a window cut
  short is classified when it holds half a window, dropped otherwise.
- **Spans.** A class scoring at least `HEARING_SOUND_MIN_SCORE` (`sound_min_score`;
  default 0.3) in a window is in it. A class in a window that the window before did not
  have begins a span: `soundrecog.start-of-input` with the class in `sound` and its
  `score`, `started_at` the window's start, as soon as that window is classified —
  about a window after the sound began, the moment a consumer can act. The first window
  without it ends the span: `soundrecog.recognition-complete`, the start's `request_id`,
  `ended_at` the end of its last window, `score` the mean over its `windows` and
  `peak_score` the highest. Windows more than half a window apart (a gap in the
  packets, a window the engine failed on) are not consecutive, so every span ends at a
  gap. A sender that stopped sending for a window ends its spans then, by the clock.
- **Overlaps.** Each class has spans of its own: speech over music is two spans at once,
  and so is a class with its broader one. Spans of one class do not overlap and come in
  order.
- **Scores** are the engine's, to 0.001, each class on its own (0–1), not shares of a
  whole. `model` is the engine's name for the model that classified.
- **The engine failed** on a window: that window is skipped (and logged), and the gap it
  leaves ends the spans; nothing is reported of it.
- **Facts only.** What a class means for a call — that music after the answer is a
  radio, that a beep is a voicemail's — is the consumer's.

### `recognition-complete`

- `text` — the transcription as STT returned it; may be empty (it was speech
  to the detector but words to nobody).
- `language` — what STT reports (the hint, or its guess).
- `model` — who transcribed it: the router's deployment when the answer names one
  (LiteLLM's `x-litellm-model-id` header, the deployment's `model_info.id`), else the
  answer's own `model` field, else the model asked for (`STT_MODEL`, a session's
  `stt_model`). A router that fell back to another provider shows that provider, so a
  transcript from a fallback is visible as such. Words that came on `hearing_in` (§4.2)
  were not transcribed and carry none.
- `completion_cause` — RFC 6787 §9.4.11: `success` (000); `no-match` (001) when the text
  came back empty; `success-maxtime` (008) when the utterance was cut at
  `HEARING_MAX_UTTERANCE`; `recognizer-error` (006) when transcription failed
  (STT unreachable, 5xx after the router's fallbacks, or no answer within
  `HEARING_STT_TIMEOUT`) — `text` is then empty. The utterance happened either way.
- `error` — only on `recognizer-error`: what failed, one line of at most 200
  characters — the transport error (the door unreachable, a timeout), or the HTTP status
  and the start of the answer's body (a router's names the providers it tried). The
  engine's key and any bearer value are blanked. `model` is then the model asked for.

Times are hearing's clock (RFC 3339, UTC, ms), placed by the RTP timestamps of the
packets, so jitter on the way does not move them. The timestamps are read past their
32-bit wrap (≈24.85 h at 48 kHz, ≈6.2 days at 8 kHz), so a session of days keeps its
times going forward; the arrival clock only tells which wrap a timestamp is in, so a
silence longer than half a wrap still reads forward.

## 4. Input

### 4.1 `audio_in`: sound as RTP

RTP over UDP to `audio_in`. One port per session from `44000–44199`, on the internal
network only. The port listens on every interface hearing has, and `audio_in` names it by
`AUDIO_IN_HOST` as given, never resolved inside hearing: a sender on any of hearing's networks
resolves that name on its own side.

| Payload type | Format | From whom |
|---|---|---|
| 0 | PCMU, 8 kHz | a phone line, as the call carries it |
| 8 | PCMA, 8 kHz | a phone line, as the call carries it |
| 96 | L16, 48 kHz, mono, network byte order | a browser line, a recording — what speech sends |

Opus (111) when a browser line needs it.

- **Band is the sender's.** A phone line sends its G.711 as it came from the trunk —
  no widening to 48 kHz that would only pretend.
- **Every sender is heard.** An ear is in the air: several mouths may speak into one
  `audio_in`, and a mouth that reopens its stream comes back as another SSRC. Each SSRC
  is a source of its own — its own payload type, jitter buffer and time placement,
  detector, utterances and transcriptions — named in the events as `source` (§3).
  Sources are not mixed: a driver that wants one stream of everything said makes it
  from the events, since what to merge and how is the perceiving side's business, not
  hearing's.
- **Named.** A sender may say who it is: its CNAME (RFC 3550 §6.5.1) in an RTP header
  extension, `urn:ietf:params:rtp-hdrext:sdes:cname` (RFC 7941), in RFC 8285's two-byte form
  (`0x1000`; a name is longer than the one-byte form's 16) under the local identifier `1` —
  fixed here, as the payload types are, for there is no signalling to agree on one. It is a
  URN of a SenML name's characters (RFC 8428 §4.5.1), at most 255; anything else there is
  passed over. Said on its first packet, it names the sender from its first word; it need
  not be on every packet, and holds while the source is in the session. A sender that says
  another name, or its first one later, is another `source` from that packet on: an utterance
  in progress is reported under the name it began with. Two SSRCs that say one name are heard apart, as any
  two, and told under one `source`. Hearing believes it, as it does an SSRC.
- **Bounded.** At most `HEARING_MAX_SOURCES` sources at once per session; a packet of a
  new SSRC over that is dropped. A source that sends nothing for
  `HEARING_IDLE_TIMEOUT` leaves the session (an utterance in progress is reported first),
  and its place is free; if it sends again it is heard anew.
- **A source follows its payload type.** RFC 3550 lets one SSRC change payload type, and a
  line does: early media in PCMA, the answer in PCMU, one stream with its sequence and
  timestamps going on. Between payload types of one clock (PCMU and PCMA) each packet is
  decoded by its own type and nothing else changes — the jitter buffer, the time placement
  and the utterance in progress go on, so a word across the change is one word. Onto
  another clock (G.711 at 8 kHz and L16 at 48 kHz) the source starts over: timestamps of
  two clocks cannot be read against each other (RFC 7160), so its times are placed anew
  from arrival, never before what it already placed, and what waited in the jitter buffer
  (at most 60 ms) is dropped; it stays the same `source`, and a late packet of the old
  clock is dropped rather than switching it back. A payload type outside the table (an
  RFC 4733 telephone-event, comfort noise) is dropped and changes nothing. Another SSRC
  on another payload type is another source, and fine.
- Packets of each source are ordered by sequence number in a short jitter buffer
  (`60 ms`); a lost packet is silence.

Inside, everything is brought to 16 kHz mono for the detector and for STT.

### 4.2 `hearing_in`: words already heard, as SenML

Some ears transcribe for themselves: a phone line whose provider sends a transcript, a
device with its own recogniser. Their words come to hearing so that hearing, and only
hearing, says what was heard — whoever forwards them (a body's ear) does not report them
itself.

`POST {hearing_in}` with a SenML pack (RFC 8428), `Content-Type: application/senml+json`
(`application/json` is taken too), on the same `PORT` as MCP. A record is known by the last
segment of its resolved name (`bn` + `n`, after `:`, `/` or `.`), so a sender names itself
in `bn` and the record in `n`:

| `n` | value | becomes |
|---|---|---|
| `speech` | `vs`: the words heard ("Is anyone there?") | `start-of-input` and its `recognition-complete`, together; or, of a sender that began, that input's `recognition-complete` |
| `start-of-input` | `vs`: what began, `speech` | `start-of-input`: the sender began to speak, its words to follow |

```json
[{"bn": "urn:dev:line7:", "bt": 1795813200, "n": "speech", "t": 14.25, "vs": "Is anyone there?"},
 {"n": "speech", "t": 16, "vs": "Hello?"}]
```

**A beginning of its own** (UNIT-291). Whoever knows that somebody speaks before it knows the
words says so, and a consumer can act on it (barge-in is built on it, §3) while they are
still being said:

```json
[{"bn": "urn:body:mira:", "bt": 1795813200, "n": "start-of-input", "vs": "speech"}]
```
```json
[{"bn": "urn:body:mira:", "bt": 1795813204.2, "n": "speech", "vs": "Is anyone there?"}]
```

- The next `speech` of the same sender ends that input: one `request_id`, `started_at` the
  time of the first record, `ended_at` of the second (not before the first).
- Blank words end it too, `no-match` with an empty `text`: somebody began and was cut before
  a word, or its words are not for this ear. Blank words of a sender that began nothing are
  refused, as ever.
- One sender says one thing at a time: a `start-of-input` while its last is open ends that
  one, `no-match`. Senders are apart, and so is a state told by one that is speaking
  (`is_state`): it is an utterance of its own and ends nothing.
- A start always has its end (§3): one whose words have not come within
  `HEARING_WORDS_TIMEOUT` is ended `no-match`, and so is what is open when the session closes.
  Words that come after that are words without a beginning.

**One phrase, one form.** A sender told in words is not to be recognised in the sound too, or
it is heard twice: hearing does not compare. An ear whose speakers come in words, with their
sound beside (for its taps, a recording), is opened with a `recognize` without `speech`, or
`[]`.

A `speech` record with no beginning is one utterance with its own `request_id`, reported as a short burst's is
(§3, Short): its `start-of-input` and `recognition-complete` together, in the pack's order.
Packs of one session are reported whole and do not interleave. The events are those of
§3, with:

- `source` — the record's name without its last segment: the sender's `bn`
  (`urn:dev:line7:`), so a consumer tells senders apart, and tells them from RTP sources.
  A record whose name has no sender part is refused.
- `input_type` — `speech`: the words were said; MRCP's Input-Type is what the person did
  (speech or DTMF), not how hearing got it (§7).
- `completion_cause` — `success`; `text` — `vs` as sent; `language` — the session's
  `speech_language` (empty when none).
- `started_at` and `ended_at` — the record's time, both, unless its sender began: SenML has no duration, and its
  `ut` is how often a sensor updates, not when an utterance ended. **Time** is SenML's:
  `bt` + `t`, seconds. At or above 2^28 it is absolute (Unix time); below, relative to the
  pack's arrival (RFC 8428 §4.5.3) — read once when the request comes. No time is the
  arrival. Base fields carry on to the records after them, as SenML says. Times are kept
  to the millisecond.
- **`is_state`** (UNIT-258) — `true` on a record, a boolean beside SenML's own fields, says
  the sender tells what is there and not what happened (a room's scenery, sent on every
  look around); its `recognition-complete` carries `is_state: true`. The record's own: no
  base field sets it for those after. Absent, the event says nothing of it: an occurrence.
- **`visit`** (UNIT-263) — a string on a record, its sender's mark of the visit a state is
  told on, is passed on in its `recognition-complete` as it came, and means nothing here;
  absent, the event has none.
- The whole pack is checked before any of it is taken: a record of another name, a
  record with no sender, missing or blank words (but those that end a beginning), a
  `start-of-input` of anything but `speech`, a must-understand field (`…_`) is `400`
  and nothing of the pack is heard.
- Answers: `202 {"accepted": n}` once its events are out; `400`/`413`/`415` bad input; `404`
  unknown session; `410` closed. A pack is at most 1 MiB. A pack is input: it keeps a
  session from idling out as a packet does.

Why SenML here, as sight's `sight_in`: words already heard have no stream; a record with
a name, a time and a string is what they are.

## 5. Limits and config

| Variable | Meaning | Default |
|---|---|---|
| `STT_URL` | an OpenAI-shaped audio base | `http://litellm:4000/v1` |
| `STT_KEY` | its bearer (a router's key); empty for an engine | — |
| `STT_MODEL` | OpenAI's `model`: the router's group, or the engine's name; a session's `stt_model` instead | `stt` |
| `HEARING_STT_TIMEOUT` | how long one transcription may take, a deadline of its own per call; past it the utterance is heard with `recognizer-error`; a session's `stt_timeout_ms` instead. Not above zero stops hearing at start | `15s` |
| `HEARING_VAD` | `silero` (through `VAD_URL`) or `energy` | `silero` |
| `VAD_URL` | the VAD engine | `http://vad:8096` |
| `HEARING_ONSET` | speech shorter than this is not reported; a session's `onset_ms` instead | `200ms` |
| `HEARING_MERGE_WINDOW` | a pause this long ends an utterance; a session's `merge_window_ms` instead | `400ms` |
| `HEARING_SHORT` | a burst under the onset: `transcribe` (reported if STT finds words) or `drop` | `transcribe` |
| `HEARING_PREROLL` | audio before the first speech window that goes to STT; `0` for none; a session's `preroll_ms` instead | `300ms` |
| `HEARING_MAX_UTTERANCE` | an utterance is cut at this length | `25s` |
| `HEARING_WORDS_TIMEOUT` | how long after a `start-of-input` on `hearing_in` its words may come; then it is ended without them (§4.2). Longer than the longest phrase of whoever sends it, a slow voice's pauses included | `2m` |
| `HEARING_MAX_SESSIONS` | sessions at once | `4` |
| `HEARING_MAX_SOURCES` | senders heard at once in one session (§4) | `8` |
| `HEARING_IDLE_TIMEOUT` | no packets this long closes a session (a session's `idle_timeout_ms` instead, `0` never); a source silent this long leaves its session | `2m` |
| `AUDIO_IN_HOST` | the name senders reach hearing by, given out as is | `hearing` |
| `AUDIO_IN_PORT_MIN` / `MAX` | the `audio_in` range | `44000` / `44199` |
| `HEARING_IN_URL` | the base senders reach hearing by; `hearing_in` is `{HEARING_IN_URL}/in/{session_id}` | `http://hearing:8080` |
| `HEARING_DTMF_INTERDIGIT` | a pause this long after a key completes the run (§3, DTMF); a session's `dtmf_interdigit_ms` instead | `2s` |
| `HEARING_TONES_PLAN` | the shipped tone plan (`eu`, `na`) of a session that asks for `tones` and gives no `tones_plan`; empty: such a session is `bad_argument`. A name hearing does not ship stops it at start | — |
| `HEARING_LEVEL_SILENCE_DBFS` | sound below this level is silence (§3, Level); a session's `level_silence_dbfs` instead | `-40` |
| `HEARING_LEVEL_SILENCE` | a silence is reported once it has lasted this long; a session's `level_silence_ms` instead | `2s` |
| `HEARING_LEVEL_INTERVAL` | the level is reported over windows this long; a session's `level_interval_ms` instead | `1s` |
| `HEARING_QUALITY_INTERVAL` | a source's RTP figures are reported this often while its packets come; a session's `quality_interval_ms` instead | `5s` |
| `VOICE_URL` | the voice engine's base: `POST {VOICE_URL}/audio/embeddings` (§3, Voice) | `http://voice:8097/v1` |
| `VOICE_KEY` | its bearer; empty for an engine | — |
| `VOICE_MODEL` | the `model` named to it | `voice` |
| `HEARING_VOICE_MIN` | an utterance shorter than this is not measured (`no-match`) | `1s` |
| `HEARING_VOICE_JOINED_MIN` | how much speech a source's shorter utterances must make together to be measured as one (§3, Voice, Joined) | `2s` |
| `SOUND_URL` | the sound engine's base: `POST {SOUND_URL}/audio/classifications` (§3, Sound) | `http://sound:8098/v1` |
| `SOUND_KEY` | its bearer; empty for an engine | — |
| `SOUND_MODEL` | the `model` named to it | `sound` |
| `HEARING_SOUND_WINDOW` | the sound is classified in windows this long; a session's `sound_window_ms` instead | `2s` |
| `HEARING_SOUND_MIN_SCORE` | a class scoring less in a window is not in it; a session's `sound_min_score` instead | `0.3` |
| `REDIS_ADDR` | where `hearing_events` goes | — |
| `PORT` | MCP, `hearing_in` and `GET /health` | `8080` |

The defaults for onset and merge were paid for in real calls
(200 ms to send to STT, 400 ms of silence to end a turn).

## 6. Open

- **Other recognisers** — each a resource with its own events, chosen through
  `recognize`, built as §8 says.
- **Keys out of band** (RFC 4733): a line that gets them could pass them on as a pack on
  `hearing_in`, reported as `dtmfrecog`, as words already heard are as `speechrecog`.
- **Attention at runtime** — `recognize` in `set_params`, to change it on a live session (start or
  stop transcribing without reopening), when a driver needs it.
- **Partial transcripts** (MRCP has none; a `speechrecog.partial` of our own) while someone is still talking —
  needs a streaming STT (OpenAI's `stream`), which our engines do not have.
- **Hearing ourselves**: speech sends a copy of what it plays as a reference, hearing
  subtracts it (echo cancellation) or at least marks what overlaps our own speech.
- **Who a source is**, when its sender does not say (§4.1, Named): a caller on a phone line
  is an SSRC. Knowing a voice again is for its embedding (§3, Voice) and the consumer.

## 7. Vocabulary: MRCPv2

The events are MRCPv2's speech recognizer's (RFC 6787 §9, resource type `speechrecog`):
START-OF-INPUT (with Input-Type `speech`, §9.4.5) and RECOGNITION-COMPLETE with its
Completion-Cause. The sense that hosts it is named for the persona (`senses/hearing`), and
`ce_source` carries that name. Where this contract leaves MRCP, on purpose:

- hearing listens all the time a session is open; each utterance is an implicit RECOGNIZE
  request with its own `request_id`. There is no RECOGNIZE method, no grammar, and the
  result is plain text, not NLSML. What NLSML's `<input mode="speech">` would say rides
  on RECOGNITION-COMPLETE as `input_type` (`speech`), the same word START-OF-INPUT
  carries, so a reader of the recognition alone knows the words were said (UNIT-128).
  Words that came on `hearing_in` are `speech` too: they were said, only recognised
  elsewhere; Input-Type names the person's mode (speech or DTMF), and a reader that quotes
  what was said quotes them. Their `source` (a base name, not an SSRC) tells where they
  came from.
- A client's answer to START-OF-INPUT — BARGE-IN-OCCURRED to the synthesizer (§8.8) — is
  not hearing's: hearing decides nothing.
- Sessions are opened and closed over MCP, not as MRCP channels over SIP/SDP;
  `session-closed` has no MRCP event behind it.

The keys are MRCPv2's DTMF recognizer's (resource `dtmfrecog`): START-OF-INPUT with
Input-Type `dtmf`, RECOGNITION-COMPLETE with its Completion-Cause, and two of its headers
as `open`'s arguments — Dtmf-Interdigit-Timeout (`dtmf_interdigit_ms`) and Dtmf-Term-Char
(`dtmf_term_char`). Where this leaves MRCP: no grammar, so no `match` or `no-match` against
one — every run is a `success`; the keys are a plain string in `digits`, not NLSML's
`<input mode="dtmf">`; there is no Dtmf-Term-Timeout and no Dtmf-Buffer-Time, since hearing
listens all the time and a run is complete on the inter-digit pause alone.

MRCP has no resource for call-progress tones; `tonerecog` is ours, made the shape of its
recognizers (§8). Its Input-Type, `tones`, is not one of MRCP's either: what was heard
was no person's input but the line's.

Nor has it one for a voice: MRCPv2's speaker verification resource (`speakverify`, RFC 6787
§11) enrolls voiceprints and verifies a claimed identity — the deciding this contract leaves
to the consumer. `voicerecog` only measures, in the shape of the recognizers; its
`request_id` is the utterance's own, since what it measures is that utterance.

`soundrecog` is ours too, and so is its Input-Type, `sound`: what was heard is whatever
made the sound, a person or not.

## 8. Recognisers: the pattern

`dtmf` was the first recogniser after `speech`; `tones`, `level`, `quality`, `voice` and `sound` came after
it and are built the same way:

- **Name and resource.** A recogniser has a short name for `recognize` (`dtmf`) and an
  MRCP-style resource for its events, `<name>recog` (`dtmfrecog`), even where MRCP has
  none. Its events are `<resource>.start-of-input` when something begins and
  `<resource>.recognition-complete` when it is complete — `request_id`, `source`,
  `input_type` (its name), `completion_cause`, `started_at`, `ended_at` and what it
  recognised under a field of its own (`digits`, `tone`). A recogniser whose finding has no start
  and end (a measurement over a span) may report only `recognition-complete`; it says so
  here. One that finds both — `level`: silences, which begin and end, and the level over
  windows, which is measured — names what each event is in `finding` (`silence`, `level`);
  a measurement's `recognition-complete` has a `request_id` of its own and no
  `start-of-input`, so the guarantee below still holds for every start, and a consumer
  that wants only one kind reads one value of `finding` instead of telling them apart by
  whether a start came. Two resources for one recogniser would split one `recognize` value
  across two event families; one field keeps the resource the recogniser's. A recogniser that knows what it heard by
  the time it reports the start names it on `start-of-input` too: `tones` can only tell a
  tone's start once its cadence is heard, so its `start-of-input` comes then, `started_at`
  reaching back, and carries `tone` — the moment a consumer can act on it is that event,
  not the end. The session's end is `speechrecog.session-closed`, one per session; a recogniser
  has none of its own.
- **Per session.** Asked for in `recognize`; never made otherwise, so a session pays only
  for what it asked. Its own arguments are `<name>_<what>` on `open` (`dtmf_term_char`),
  MRCP's header names where MRCP has the header, deployment defaults in `HEARING_<NAME>_…`;
  one given without its recogniser is `bad_argument`. What a recogniser needs to know
  before it can hear anything (a tone plan) is an argument too, never built into its
  detector; a deployment may name a default of the ones the unit ships
  (`HEARING_TONES_PLAN`), and without either the open is `bad_argument`.
- **Where it taps.** The 16 kHz mono samples of each source (§4.1), with their RTP-placed
  times, after decoding and resampling: one instance per source, as speech has one
  detector per source. Times in its events are that timeline's. A recogniser that needs
  what decoding throws away (RTP quality: loss, jitter, sequence) taps `rtpin` per source
  instead, and says so here. `quality` does: an `rtpin` of a session that asked for it
  hands each packet of a source as it came — sequence number, timestamp, clock, arrival,
  and whether its place was already played — beside the samples, and such a recogniser
  takes them as well as (or instead of) `hear`ing; a session that did not ask pays
  nothing for it. A recogniser that measures another's findings taps that recogniser:
  `voice` is made by its source's `speech` recogniser and given each utterance it
  reports, with its audio; it reports under the utterance's `request_id` (one of its own for several joined), and is asked for
  only beside the one it taps.
- **In the code.** What finds things is a package of its own, `internal/<name>`, that
  knows samples and times only — no session, no events, no I/O — and is tested on
  synthetic signals. Where an engine finds them (`sound`), the package cuts the windows and
  makes the spans of the engine's scores, and the engine's client is a package beside it
  (`internal/classify`). Beside it, `<name>recog.go` in the unit's package turns its findings
  into events for one source: it implements the source's `recognizer` (`hear` the samples,
  `quiet` when the sender sent nothing for a while, `end` when the source or session ends,
  `release` what it holds outside), and has an emitter of its own, so its events are in
  order and never wait for another recogniser's.
- **Guarantees** are §3's: every `start-of-input` has exactly one `recognition-complete`
  of its resource, before the session's one `session-closed`; what is open when the
  source leaves or the session ends is reported with what there is.
