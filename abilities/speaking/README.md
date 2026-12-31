# abilities/speaking — speaking onto a session's line

`speech` speaks. It takes text through MCP tools, turns it into audio with
a TTS engine behind OpenAI's `/v1/audio/speech`, and sends that audio out over RTP/UDP to a target on the
session's line. It decides nothing: what to say, when, and to whom is the
session's business. The contract lives in [CONTRACT.md](CONTRACT.md) (C4).

## What it gives

MCP tools over streamable HTTP on `PORT` (default `8080`), named for MRCPv2's
synthesizer verbs (RFC 6787 §8; CONTRACT.md §7):

| tool                | args                          | returns            | error codes                                                    |
|---------------------|-------------------------------|--------------------|----------------------------------------------------------------|
| `open`              | `to`, `voice_name`, `codec?`  | `{"session_id"}`   | `unsupported_codec`, `unknown_voice`, `capacity`, `bad_target` |
| `speak`             | `session_id`, `text`, `synthesis_timeout_ms?`, `kill_on_barge_in?`, `voice_name?`, `more?` | `{"request_id"}` | `unknown_session`, `bad_argument`, `nothing_to_say` (no letter or digit in `text`: "?", "...", ""), `unknown_voice` |
| `append`            | `session_id`, `request_id`, `text`, `more?` | `{"ok": true}` | `unknown_session`, `not_open` (closed, cut, over, or not of this session) |
| `stop`              | `session_id`                  | `{"ok": true}`     | `unknown_session`                                              |
| `barge_in_occurred` | `session_id`                  | `{"ok": true}`     | `unknown_session`                                              |
| `close`             | `session_id`                  | `{"ok": true}`     | `unknown_session`                                              |

Errors come back as `isError: true` MCP results whose text starts with the
code. `open` fails at once (no queue); there is no default or substitute
voice; the only codec this step sends is `L16`. A `speak` may name its own
`voice_name` (MRCP Voice-Name per SPEAK), another engine's too: that phrase only is
in it, the session's voice stays for the next, and the RTP stream goes on unbroken.

A phrase may grow: `speak` with `more: true` leaves it open, each `append` adds
text (any, half a word too), the `append` without `more` closes it. Each sentence
plays once its end and the space after it have come; one `speak-complete` for
the whole. A phrase nobody feeds for `SPEECH_APPEND_TIMEOUT` is closed by
itself; one cut by a barge-in refuses more text, `not_open`.

A session id is `spk-` + 8 hex, a request id is `utt-` + 8 hex.

## The audio

Outbound only: RTP/UDP, payload type 96, one SSRC per session for its whole
life, sequence number +1 per packet, timestamp advancing +960 per 20 ms frame
and keeping advancing through silence. Each payload is 960 int16 samples of
48 kHz PCM, big-endian — 1920 bytes. `speech` opens no inbound audio port.

## The events

On the Redis stream `speech_events`, CloudEvents envelope (C0 §5),
`ce_source=/abilities/speaking`, `ce_subject` = the session id:

- `speechsynth.speech-marker` — `{"session_id", "request_id", "text", "rtp_timestamp", "model"}`:
  a sentence of a request starts to go out, `rtp_timestamp` its first frame's
  (MRCP's SPEECH-MARKER by the stream's own clock), so a listener finds where in
  the sound each sentence began; before the request's `speak-complete`. `model`
  is who said it: the TTS answer's `x-litellm-model-id` (a router's deployment),
  else the model asked for; `"cached": true` when a cache in front answered
  `X-Cache: HIT`.
- `speechsynth.speak-complete` — `{"session_id", "request_id", "completion_cause", "spoken", "models"}`
  (`models`: the markers' `model`s, in sentence order),
  plus `"kept_on_barge_in": true` for a request whose `speak` set
  `kill_on_barge_in` false and that a `barge_in_occurred` left playing.
  One per `speak`, in the order they came, always before `session-closed`.
  `spoken` is a word-boundary prefix of the text (a word more than half sent
  counts; empty if the request was dropped before it began).
  `completion_cause` is `normal` only when the whole text was sent; `barge-in`
  or `cancelled` when `barge_in_occurred` or `stop`/`close` cut it; `error`
  when a piece the engine failed, or did not deliver within the phrase's
  `synthesis_timeout_ms`, ends it there (`spoken` up to it) — the session
  goes on.
- `speechsynth.session-closed` — `{"session_id", "reason"}`, reason `closed` (the tool),
  `idle` (quiet longer than `SPEECH_IDLE_TIMEOUT` with nothing queued or
  playing), or `failed`. Always the last event for the session. Closing an
  already closed session is `{"ok": true}` again, with no second event.

## Configure

| var                   | default                    | meaning                                        |
|-----------------------|----------------------------|------------------------------------------------|
| `TTS_URL`             | `http://litellm:4000/v1`   | OpenAI-shaped audio base (router or engine)   |
| `TTS_KEY`             | —                          | the router's bearer; empty for an engine      |
| `REDIS_ADDR`          | `localhost:6379`           | event stream, through `units/shared/redis`          |
| `SPEECH_MAX_SESSIONS` | `4`                        | how many sessions at once                     |
| `SPEECH_IDLE_TIMEOUT` | `2m`                       | quiet time that ends a session by itself      |
| `SPEECH_SYNTHESIS_TIMEOUT` | `10s`                 | a phrase's wait for its audio when `speak` names none; the only bound on synthesis here, so those of a router or a cache at `TTS_URL` must be longer |
| `SPEECH_APPEND_TIMEOUT` | `10s`                   | a growing phrase's wait for its next `append` |
| `PORT`                | `8080`                     | MCP and `/health` (`{"status":"ok"}`)         |

## Run

```sh
cd speech
go run ./cmd/app            # needs an audio door at TTS_URL and Redis reachable
```

or the Dockerfile, which builds `cmd/app`.

## Tests

`go test ./...` against a fake OpenAI audio door (known-sample WAV over
httptest), a UDP loopback tap for the RTP, and an in-memory publisher:
RTP shape and pace, two says in order, the timestamp jump over a gap, a
mid-utterance close (cut + drop + cancellation), a mid-utterance stop (the
same cut, the session and its RTP stream going on), a TTS failure ending one
utterance while the session goes on, a stalled engine failing the phrase
within its `synthesis_timeout_ms` and by nothing sooner (a door slower than 30 s, on
`testing/synctest`'s clock), a `kill_on_barge_in: false` phrase finishing
after `barge_in_occurred` while the one behind it is cut, each sentence naming the
model that said it (the door answering `x-litellm-model-id` and `X-Cache`), every
error code, the idle timeout, and a phrase that grows: fed in pieces, its first
sentence plays before the close, a tail with no end at the close, one
`speak-complete`; cut by a barge-in it refuses more; left open it ends at the
append timeout; one queued behind it waits.

## Not this step

Opus. Cutting a long first sentence earlier (at a comma).

## Showcase

```bash
cd showcase && docker compose up --build --abort-on-container-exit demo
```

Builds speaking with `engines/tts/piper` behind a small nginx door that answers
`x-litellm-model-id: line-piper`, as a LiteLLM router names its deployment. The demo opens a session whose audio
comes to it, starts a long phrase, sends `barge_in_occurred` a second in, then
a short phrase, and prints the two `speak-complete` events: the first `barge-in`
with the words that went out, the second `normal` and whole. Then a phrase spoken
with `kill_on_barge_in: false`, a cuttable one queued behind it, and a barge-in a
second in: the first comes back `normal`, whole, `kept_on_barge_in: true`; the
second `barge-in` with nothing spoken. Last, a phrase in `piper_denis` named by its
`speak`, then one in the session's `piper_ljspeech` again, both `normal` on the same
stream, and a `voice_name` of `denis` refused, `unknown_voice`. Every
`speech-marker` carries `model: line-piper` and every `speak-complete` the
`models` of its sentences, in order; the demo fails otherwise. And a phrase fed
in pieces a few characters at a time, as a model writes it: its first audio
comes before the last `append`, and it ends in one `speak-complete`, whole.

## Check

```bash
bash check.sh
```
