# hearing

The sense of hearing (contract C5, `CONTRACT.md`): it listens to a stream of RTP
audio and runs on it the recognisers a session asked for — `speech` decides
where speech starts and ends and transcribes each utterance, `dtmf` hears the
keys of a telephone keypad in the sound, `tones` hears call-progress tones (ringback,
busy, SIT, a beep, fax) of a tone plan the session gives, `level` reports silence and the
line's level, `quality` the RTP loss and jitter of each sender, `voice` a speaker
embedding of each utterance, `sound` the kinds of sound heard (speech, music, a dog,
a beep) in spans — and publishes what it heard as events. Words already heard elsewhere (a line that
transcribes itself) come in as SenML on `hearing_in` and are reported the same
way, so what is recognised is always said by the sense. It decides nothing else — acting on the
words is someone else's job.

## What it does

- Serves three MCP tools over streamable HTTP on `PORT` (default **8080**):
  - `open(recognize?, speech_language?, stt_model?, stt_prompt?, stt_timeout_ms?, onset_ms?, merge_window_ms?, preroll_ms?, idle_timeout_ms?, dtmf_interdigit_ms?, dtmf_term_char?, tones_plan?, level_silence_dbfs?, level_silence_ms?, level_interval_ms?, quality_interval_ms?, sound_window_ms?, sound_min_score?)` → `{"session_id": "hr-…", "audio_in": "host:port", "hearing_in": "http://hearing:8080/in/hr-…"}`; the ear and the timings default to the deployment's, a session may have its own (CONTRACT §2.1). `idle_timeout_ms: 0` opens an ear that silence never closes.
    `audio_in` is a **string** `host:port` the caller sends RTP/UDP to.
    `recognize` is a list of `"speech"` (the default), `"dtmf"`, `"tones"`, `"level"`, `"quality"`, `"voice"` (only beside `"speech"`) and `"sound"`, e.g.
    `["speech", "dtmf"]`; a recogniser not asked for is never made (a
    dtmf-only session asks no VAD and no STT). `dtmf_interdigit_ms` and
    `dtmf_term_char` are dtmf's own: given without `"dtmf"` they are
    `bad_argument…`, and so are `level_silence_dbfs`, `level_silence_ms`
    and `level_interval_ms` without `"level"`, and `quality_interval_ms`
    without `"quality"`. `tones` needs `tones_plan`: a shipped plan's name (`"eu"`,
    `"na"`, from `tone_plans/`) or a plan object (CONTRACT §3, Tones), unless
    `HEARING_TONES_PLAN` names one; without either, or with a plan that is none,
    `bad_argument…`. Over the session limit → tool error `capacity…`; an
    unknown value → `unsupported_recognizer…`.
  - `set_params(session_id, speech_language)` → `{"ok": true}`: a live session's
    language changed, or cleared with `""`, from the next utterance on; the
    session, its addresses and its events stay (CONTRACT §2.4).
  - `close(session_id)` → `{"ok": true}`. A session that no longer exists is
    the error `unknown_session…`. Closing twice is `{"ok": true}` and does
    not repeat events.
- Listens on one UDP port per session, allocated from
  `AUDIO_IN_PORT_MIN..MAX` (default **44000–44199**). Every RTP SSRC on the
  port is a source of its own (several mouths in one ear, a mouth that reopened
  its stream): its own jitter buffer, VAD, utterances and STT, named in the
  events as `source`. At most `HEARING_MAX_SOURCES` (default 8) at once; a
  source silent for `HEARING_IDLE_TIMEOUT` leaves the session and frees its
  place. A source follows its sender's payload type: PCMU and PCMA are told
  apart per packet, so a line whose answer switches G.711 flavour is heard
  across the switch; onto another clock (G.711 and L16) the source starts over
  (CONTRACT §4.1).
- Serves `hearing_in` on the same `PORT`: `POST /in/{session_id}` with a
  SenML pack (RFC 8428, `application/senml+json`; `application/json` too) of
  records named `speech`, `vs` the words, the sender named in `bn`
  (`urn:dev:line7:`), the time in `bt`+`t` (absolute at or above 2^28, else
  relative to arrival; none is arrival). Each record becomes a
  `start-of-input` and its `recognition-complete` (`input_type: speech`,
  `source` = the sender's name, `started_at` = `ended_at` = its time,
  `language` = the session's). A sender that knows somebody speaks before it
  knows the words posts `start-of-input` (`vs` `speech`) first: the start is
  reported then, and its next `speech` record ends that input, blank words as
  `no-match` (CONTRACT §4.2). An ear told in words only is opened with
  `recognize: []`: nothing is listened for in its sound. The whole pack is checked first: `202
  {"accepted": n}`, `400`/`413`/`415`, `404` unknown session, `410` closed. A
  pack keeps an idle session awake as a packet does (CONTRACT §4.2).
- Accepts payload types 0 (PCMU 8 kHz), 8 (PCMA 8 kHz) and 96
  (L16 48 kHz mono, network byte order). A 60 ms sequence-ordered jitter
  buffer tolerates reordering; a lost packet becomes silence. Internally
  everything is 16 kHz mono (8 kHz is interpolated up, 48 kHz is averaged
  down by 3).
- Runs VAD over 32 ms windows. Silero (default) posts each 512-sample window
  as exactly 1024 bytes of little-endian int16 to `POST /vad/{id}` on
  `VAD_URL` and deletes the state on `DELETE /vad/{id}`; `prob >= 0.5` is
  speech. `HEARING_VAD=energy` uses RMS > `HEARING_ENERGY_THRESHOLD`
  (default 500) locally instead. A window the engine cannot judge (an error,
  a timeout) is heard as silence; the first such window of a source and its
  recovery are logged, with how much was heard as silence, so a failing
  engine does not pass for nobody speaking.
- A speech window is a **candidate** until it has lasted `HEARING_ONSET`
  (default 200 ms) of wall-clock audio — a shorter burst raises no early
  `start-of-input` (see below). Once started, silence of `HEARING_MERGE_WINDOW` (default 400 ms) — or no packet
  at all for that long, when a sender stops sending — or
  `HEARING_MAX_UTTERANCE` (default 25 s) ends the utterance and it is
  transcribed by `POST /v1/audio/transcriptions` (multipart `file`, WAV, 16 kHz
  PCM, `language` = the session's `speech_language` when the utterance began) on `STT_URL` (LiteLLM).
  STT failure yields `speechrecog.recognition-complete` with
  `"completion_cause": "recognizer-error", "text": ""`, an `error` saying what
  failed (one line, ≤200 characters: the transport error, or the HTTP status and the
  start of the body; no key) and the `model` asked for.
- A burst shorter than `HEARING_ONSET` is still sent to STT once the merge
  window closes it (`HEARING_SHORT=transcribe`, default); if words come back,
  its `start-of-input` and `recognition-complete` go out together, after the
  word. Text longer than such a burst can carry (over 50 letters per second
  of `HEARING_ONSET`) is STT inventing a sentence and is not reported.
  `HEARING_SHORT=drop` ignores it, as before.
- What goes to STT starts `HEARING_PREROLL` (default 300 ms) before the first
  speech window, since the detector rises late on an onset consonant;
  `started_at` stays where speech was detected.
- With `dtmf`, each source's 16 kHz sound also goes through Goertzel filters
  at the eight DTMF frequencies, 20 ms blocks every 10 ms (`internal/dtmf`):
  a key needs both tones for 40 ms (20 ms never is one), each above -38 dBFS,
  twist within 8 dB normal / 4 dB reverse, each the clear peak of its group,
  the pair most of the block's energy and no second harmonic — so a voice is
  no key. 40 ms of pause parts two presses of one key. Keys within
  `HEARING_DTMF_INTERDIGIT` (default 2 s, or the session's
  `dtmf_interdigit_ms`) of each other are one run: `dtmfrecog.start-of-input`
  at its first key, `dtmfrecog.recognition-complete` with the keys in
  `digits` once the pause passes (on the RTP timeline, or by the clock when
  the sender stops sending), the session's `dtmf_term_char` ends, the source
  leaves or the session ends.
- With `tones`, each source's sound goes through Goertzel filters over the
  plan's frequencies only, 64 ms Hann blocks every 10 ms (`internal/tones`): a
  block holds a tone when one frequency, or a pair of the plan, holds 85% of
  its energy with nothing an octave either side, so a voice is no tone. Bursts
  are matched against every tone's cadence at once (`[min, max]` per on and
  off); a repeating tone is recognised once its cadence and its first step
  again are heard (busy: on, off, on), a `once` tone (SIT, a beep) when it and
  the silence after it are over, a continuous one when it has sounded its
  minimum. `tonerecog.start-of-input` names the tone then, `started_at` its
  first burst; `tonerecog.recognition-complete` follows when its cadence
  breaks, with what was measured. A lost packet (20 ms) does not part a burst,
  nor does a pair whose weaker tone comes and goes near the 10 dB twist; what
  fits no tone of the plan is not reported.
- With `level`, each source's 16 kHz sound is read in 20 ms blocks
  (`internal/level`): a block below `HEARING_LEVEL_SILENCE_DBFS` (default
  -40 dBFS, or the session's `level_silence_dbfs`) is silent, and so is time
  with nothing sent. A silence that lasts `HEARING_LEVEL_SILENCE` (default 2 s,
  `level_silence_ms`) is `levelrecog.start-of-input`; the first block back at
  or above the threshold is its `levelrecog.recognition-complete`
  (`finding: silence`, the silence's own level). Every
  `HEARING_LEVEL_INTERVAL` (default 1 s, `level_interval_ms`) of the timeline
  a `levelrecog.recognition-complete` with `finding: level` gives the RMS and
  peak level of what was heard in the window, in dBFS (`-96` the floor).
- With `quality`, the session's RTP input hands every packet of a source as it
  came to `internal/quality`, beside the samples: `received` (copies and late
  ones included), `expected`, `lost`, `late` (arrived after the jitter buffer
  played its place), `reordered`, `duplicated` and RFC 3550's interarrival
  `jitter_ms`, counted from the source's first packet, reported as
  `qualityrecog.recognition-complete` every `HEARING_QUALITY_INTERVAL`
  (default 5 s, `quality_interval_ms`) of arrivals while packets come and a
  last time, `final: true`, when the source leaves or the session ends.
- With `voice` (beside `speech`), every utterance speech reports goes, with the
  audio STT got, to the voice engine (`VOICE_URL`, `POST /audio/embeddings`,
  [`engines/voice/sherpa`](../../engines/voice/sherpa/)), and comes back as
  `voicerecog.recognition-complete` under the utterance's `request_id` and
  times: `embedding`, its `dim` and the `model` that made it. An utterance under
  `HEARING_VOICE_MIN` (default 1 s) is `no-match`, unmeasured; when a source has said only such ones, they are
  measured together once their speech makes `HEARING_VOICE_JOINED_MIN` (default
  2 s), one more event with `joined` and `speech_ms`; a failed engine
  is `recognizer-error` with an `error` and the `model` asked for. Comparing voices, and remembering them, is the
  consumer's.
- With `sound`, each source's sound is cut into windows of
  `HEARING_SOUND_WINDOW` (default 2 s, `sound_window_ms`) on its timeline,
  each classified by the sound engine (`SOUND_URL`, `POST
  /audio/classifications`, [`engines/sound/sherpa`](../../engines/sound/sherpa/),
  AudioSet's classes). A class scoring at least `HEARING_SOUND_MIN_SCORE`
  (default 0.3, `sound_min_score`) in consecutive windows is a span:
  `soundrecog.start-of-input` naming it (`sound`) once its first window is
  back, `soundrecog.recognition-complete` when a window comes without it, with
  its mean `score`, `peak_score` and `windows`. Spans of different classes
  overlap; a gap in the packets, a quiet sender or a window the engine failed
  on ends them.
- Every `speechrecog.start-of-input` gets exactly one
  `speechrecog.recognition-complete` with the same `request_id`, before
  `speechrecog.session-closed`; utterances of one source never overlap (of
  different sources they may: hearing does not mix them); every `open` ends in
  exactly one `speechrecog.session-closed`,
  which is the session's last event. A silent session is closed by the idle
  timeout (`HEARING_IDLE_TIMEOUT`, default 2 min, or the session's
  `idle_timeout_ms`; `0` never).

## Events

CloudEvents 1.0 (binary mode) entries on the Redis stream
**`hearing_events`** (`REDIS_ADDR`, via `units/shared/redis`), with
`ce_source=/senses/hearing`, `ce_subject=<session_id>`, RFC 3339 UTC millisecond
timestamps placed from the RTP timeline. The types are MRCPv2's speech and
DTMF recognizers' (RFC 6787 §9; CONTRACT.md §7):

| type | data |
|---|---|
| `speechrecog.start-of-input` | `request_id`, `source`, `input_type` (`speech`), `started_at` |
| `speechrecog.recognition-complete` | `request_id`, `source`, `input_type` (`speech`), `completion_cause` (`success` \| `no-match` \| `success-maxtime` \| `recognizer-error`), `text`, `language`, `model` (who transcribed: the router's `x-litellm-model-id`, else the answer's `model`, else `STT_MODEL`; on `recognizer-error` the model asked for), `error` (on `recognizer-error`: what failed, one line), `started_at`, `ended_at` |
| `dtmfrecog.start-of-input` | `request_id`, `source`, `input_type` (`dtmf`), `started_at` |
| `dtmfrecog.recognition-complete` | `request_id`, `source`, `input_type` (`dtmf`), `completion_cause` (`success`), `digits` (`"1234#"`), `started_at`, `ended_at` |
| `tonerecog.start-of-input` | `request_id`, `source`, `input_type` (`tones`), `tone` (`"busy"`), `started_at` |
| `tonerecog.recognition-complete` | `request_id`, `source`, `input_type` (`tones`), `completion_cause` (`success`), `tone`, `cadence` (`[{"hz": [425], "on_ms": 498, "off_ms": 502}]`, per step), `cycles`, `started_at`, `ended_at` |
| `levelrecog.start-of-input` | `request_id`, `source`, `input_type` (`level`), `finding` (`silence`), `started_at` |
| `levelrecog.recognition-complete` | `request_id`, `source`, `input_type` (`level`), `completion_cause` (`success`), `finding` (`silence` — its start's `request_id` — or `level`, a window, no start), `level_dbfs`, `peak_dbfs`, `started_at`, `ended_at` |
| `qualityrecog.recognition-complete` | `request_id`, `source`, `input_type` (`quality`), `completion_cause` (`success`), `final`, `received`, `expected`, `lost`, `late`, `reordered`, `duplicated`, `jitter_ms`, `started_at` and `ended_at` (first and latest arrival) — no start-of-input |
| `voicerecog.recognition-complete` | `request_id` and `started_at`/`ended_at` (the utterance's), `source`, `input_type` (`voice`), `completion_cause` (`success` \| `no-match` — under `HEARING_VOICE_MIN` \| `recognizer-error`), `model`, `dim`, `embedding` (floats), `error` (on `recognizer-error`: what failed, one line; `model` then the one asked for), `joined` (the `request_id`s of the short utterances measured together; the event's own `request_id` is then new) and `speech_ms` — no start-of-input |
| `soundrecog.start-of-input` | `request_id`, `source`, `input_type` (`sound`), `sound` (`"Music"`), `score`, `started_at` |
| `soundrecog.recognition-complete` | `request_id`, `source`, `input_type` (`sound`), `completion_cause` (`success`), `sound`, `score` (mean), `peak_score`, `windows`, `model`, `started_at`, `ended_at` |
| `speechrecog.session-closed` | `reason`: `closed` \| `idle` \| `failed` — the session's one end, whatever it recognised |

Ids are `hr-`/`utt-`/`dtmf-`/`tone-`/`level-`/`quality-` plus 8 hex digits; `source` is who the sender says it is on its RTP (a CNAME header extension,
CONTRACT §4.1), else its RTP SSRC as
8 hex digits, or, for words that came on `hearing_in`, the sender's SenML base
name (`urn:dev:line7:`).

## Run

```
docker build -t hearing .
docker run --rm -p 8080:8080 \
  -p 44000-44199:44000-44199/udp \
  -e REDIS_ADDR=redis:6379 \
  -e STT_URL=http://litellm:4000/v1 -e STT_KEY=… \
  -e VAD_URL=http://vad:8096 \
  hearing
```

Then `GET :8080/health` returns `{"status":"ok"}`, MCP speaks on
`POST/GET :8080/mcp` (stateless, JSON) and `hearing_in` takes packs on
`POST :8080/in/{session_id}`.

## Configuration (C5 §5)

| env | default | meaning |
|---|---|---|
| `PORT` | `8080` | HTTP port for MCP, `hearing_in` and `/health` |
| `REDIS_ADDR` | — | Redis for `hearing_events` (required; boot fails without it) |
| `STT_URL` | `http://litellm:4000/v1` | an OpenAI-shaped audio base: `POST /audio/transcriptions` (multipart `file`, WAV, `model`, `language`) |
| `STT_KEY` | — | the router's bearer; empty for an engine |
| `STT_MODEL` | `stt` | OpenAI's `model`: the router's group, or the engine's name; a session's `stt_model` instead |
| `HEARING_STT_TIMEOUT` | `15s` | how long one transcription may take before the utterance is heard with `recognizer-error`; a session's `stt_timeout_ms` instead; not above zero stops hearing at start |
| `HEARING_VAD` | `silero` | `silero` or `energy` |
| `VAD_URL` | `http://vad:8096` | `POST/DELETE /vad/{id}` (silero only) |
| `HEARING_ENERGY_THRESHOLD` | `500` | RMS cutoff for the energy VAD |
| `HEARING_ONSET` | `200ms` | a candidate needs this much speech before it starts |
| `HEARING_MERGE_WINDOW` | `400ms` | silence tolerated inside one utterance |
| `HEARING_SHORT` | `transcribe` | a burst under the onset: `transcribe` or `drop` |
| `HEARING_PREROLL` | `300ms` | audio before the first speech window sent to STT; `0` for none |
| `HEARING_MAX_UTTERANCE` | `25s` | hard cut; transcribed where cut |
| `HEARING_WORDS_TIMEOUT` | `2m` | a sender on `hearing_in` that began and gave no words by then is ended without them |
| `HEARING_MAX_SESSIONS` | `4` | concurrent `open` sessions |
| `HEARING_MAX_SOURCES` | `8` | senders (SSRCs) heard at once in one session |
| `HEARING_IDLE_TIMEOUT` | `2m` | silent-for-this-long sessions close with `reason: idle` (a session's `idle_timeout_ms` instead, `0` never); a source silent this long leaves its session |
| `AUDIO_IN_HOST` | `hearing` | host advertised in `audio_in`, as is; the port listens on every interface |
| `AUDIO_IN_PORT_MIN` / `AUDIO_IN_PORT_MAX` | `44000` / `44199` | UDP port range for `audio_in` |
| `HEARING_IN_URL` | `http://hearing:8080` | the base advertised in `hearing_in` |
| `HEARING_DTMF_INTERDIGIT` | `2s` | a pause this long after a key completes the run of keys (a session's `dtmf_interdigit_ms` instead) |
| `HEARING_TONES_PLAN` | — | a shipped tone plan (`eu`, `na`) for a session that asks for `tones` without `tones_plan`; a name not shipped stops hearing at start |
| `HEARING_LEVEL_SILENCE_DBFS` | `-40` | below this level is silence (a session's `level_silence_dbfs` instead) |
| `HEARING_LEVEL_SILENCE` | `2s` | a silence is reported once it has lasted this long (`level_silence_ms`) |
| `HEARING_LEVEL_INTERVAL` | `1s` | the level is reported over windows this long (`level_interval_ms`) |
| `HEARING_QUALITY_INTERVAL` | `5s` | a source's RTP figures are reported this often while packets come (`quality_interval_ms`) |
| `VOICE_URL` | `http://voice:8097/v1` | the voice engine: `POST /audio/embeddings` (multipart `file`, WAV, `model`), OpenAI's embeddings answer |
| `VOICE_KEY` | — | its bearer; empty for an engine |
| `VOICE_MODEL` | `voice` | the `model` named to it |
| `HEARING_VOICE_MIN` | `1s` | an utterance shorter than this is not measured |
| `HEARING_VOICE_JOINED_MIN` | `2s` | how much speech such utterances must make together to be measured as one |
| `SOUND_URL` | `http://sound:8098/v1` | the sound engine: `POST /audio/classifications` (multipart `file`, WAV, `model`, `top_k`) → `{"data": [{"label", "score"}]}` |
| `SOUND_KEY` | — | its bearer; empty for an engine |
| `SOUND_MODEL` | `sound` | the `model` named to it |
| `HEARING_SOUND_WINDOW` | `2s` | the sound is classified in windows this long (`sound_window_ms`) |
| `HEARING_SOUND_MIN_SCORE` | `0.3` | a class scoring less in a window is not in it (`sound_min_score`) |

## Not here

Partial results, echo cancellation, recognizers other than speech, dtmf, tones, level, quality, voice and sound
(how the next ones are built is CONTRACT.md §8), out-of-band DTMF (RFC 4733), Opus,
compose wiring, and mcp-hub are out of scope for this unit.

## Showcase

```bash
cd showcase && docker compose up --build --abort-on-container-exit demo
```

Builds hearing with the units it needs (`engines/vad/silero`,
`engines/stt/whisper` with the `base` model, `engines/voice/sherpa`,
`engines/sound/sherpa`) and
`engines/tts/piper` as the voice. piper says a sentence, the demo opens a session with
`recognize: ["speech", "voice", "dtmf", "tones", "sound"]` and `tones_plan: "eu"`, sends the
audio to its `audio_in` as RTP (PCMU, in real time) followed by the keys
`1234#` and three cycles of European busy made in the demo, closes it, and
prints the events hearing published: `speechrecog.start-of-input`,
`speechrecog.recognition-complete` with the text, `voicerecog.recognition-complete`
under the same `request_id` with the embedding (its first values), `dtmfrecog.start-of-input`,
`dtmfrecog.recognition-complete` with the digits, `tonerecog.start-of-input`
and `tonerecog.recognition-complete` naming `busy`, the `soundrecog` spans of what
the sound was taken for (piper as `Speech synthesizer` and `Speech`, the keys as
`Dial tone`, busy as `Busy signal`), `speechrecog.session-closed`.

## Check

```bash
bash check.sh
```
