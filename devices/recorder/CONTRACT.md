# recorder — contract

Revision 1. A device: a tape recorder on the line.

## 1. What it is

It takes the RTP of a call's legs, one UDP port per leg, places every leg on one timeline,
and when the recording ends writes each leg's track and their mix as WAV into
[`artifact_store`](../../artifact_store/CONTRACT.md), then says so on its stream. It can
relay each leg on, byte for byte, so it can stand in a line that has only one destination
([`sip_phone`](../communications/sip_phone/CONTRACT.md)'s `listen`).

- **Tools** over MCP (streamable HTTP, `/mcp`): `open`, `relay`, `close`.
- **Audio in:** RTP to each leg's address, which `open` answers.
- **Files out:** `PUT /v1/{space}/{name}` on artifact_store.
- **Events** on the Redis stream `recorder_events`, envelope of
  [`contracts/events.md`](../../contracts/events.md); `ce_source` `/devices/recorder`,
  `ce_subject` the session id. Types are MRCPv2's recorder resource's (RFC 6787 §10).

### What it does not do

- does not hear: no VAD, no words, nothing judged of what it records. Silence is
  recorded as silence;
- does not know what a leg is: `far` and `near` are names the caller gives, and the
  defaults; which address points at which leg is whoever wires the call;
- does not ask for audio: nothing reaches it unless someone sends to a leg (a line's
  `listen`, a body's mouth paired with it, a relay of another recorder);
- does not keep the files: artifact_store does, under the space's own expiry;
- does not transcode what it relays: a relayed packet leaves as it came, its SSRC, sequence
  and timestamp its sender's.

## 2. Tools

Errors are MCP tool errors (`isError: true`) whose text starts with a code (§2.4).

### 2.1 `open(legs?, name?, space?, relay?, max_duration_ms?, idle_timeout_ms?)`

| Argument | Meaning | Default |
|---|---|---|
| `legs` | leg names, 1–4, `^[a-z][a-z0-9_-]{0,15}$`, not `mix` | `["far", "near"]` |
| `name` | the files' stem: `{name}.{leg}.wav`, `{name}.mix.wav` | the session id |
| `space` | artifact_store's space | `RECORDER_SPACE` |
| `relay` | `{leg: "host:port"}`: where a leg's packets go on to | none |
| `max_duration_ms` | the recording's longest, at most the deployment's | `RECORDER_MAX_DURATION` |
| `idle_timeout_ms` | nothing on any leg this long ends it; `0` never | `RECORDER_IDLE_TIMEOUT` |

```json
{"legs": ["far", "near"], "name": "call-0b8e41f2", "relay": {"far": "body:46000"}}
```
```json
{"session_id": "rec-5c21d0e7", "legs": [{"leg": "far", "address": "recorder:47000"}, {"leg": "near", "address": "recorder:47001"}]}
```

A `traceparent` in the call's `_meta` goes onto every event of the session.

### 2.2 `relay(session_id, leg, to)` → `{"ok": true}`

From now on the leg's packets go on to `to` as well; a second `relay` moves them, `to: ""`
stops it. As sip_phone's `listen`: one destination per leg.

### 2.3 `close(session_id)` → the record

Ends the recording: the legs stop taking packets and give their ports back, the files are
stored, `recorder.record-complete` goes out, and the same record is answered (§4). Closing a
session that already ended answers the record it ended with, and no second event.

### 2.4 Error codes

| Code | When |
|---|---|
| `bad_argument` | a leg, name or space outside its alphabet; more than 4 legs; a leg twice |
| `unknown_leg` | `relay` (the tool or open's argument) of a leg the session has not |
| `bad_target` | a relay `to` that is not `host:port` or does not resolve |
| `capacity` | `RECORDER_MAX_SESSIONS` recordings at once, or no free port |
| `unknown_session` | no such session, ever (or forgotten: the last 1024 ended are kept) |

## 3. Audio

- **Payload types:** 0 (PCMU) and 8 (PCMA) at 8 kHz — what a line's `listen` sends; 96
  (L16, 48 kHz, mono, network byte order) — what speaking sends. Anything else (RFC 2833
  events, comfort noise) is dropped and counted; a relay still sends it on.
- **One timeline.** It starts when `open` answers. A source (an SSRC on a leg) is placed
  where its first packet arrived, then by its RTP timestamp; when the two clocks part by more
  than 200 ms (a sender that paused without moving its timestamp, or jumped it) the source is
  placed anew where it is heard. So a lost packet is silence in its place, a late one goes
  where it belongs, a duplicate is dropped, and the legs stay in step with each other as they
  were heard here.
- **Several sources on a leg** (a mouth that reopened its stream) are added together.
- **Files:** WAV, PCM, mono, 16-bit, 16 kHz — what hearing hears too. Every track and the
  mix are as long as the longest leg, silence where a leg had nothing. The mix is the sum,
  saturating.

## 4. Events

| `ce_type` | When | `data` |
|---|---|---|
| `recorder.start-of-input` | the first packet taken on a leg | `session_id`, `leg`, `at` |
| `recorder.record-complete` | the recording ended, its files stored or not; always the session's last event | the record |

The record:

```json
{"session_id": "rec-5c21d0e7", "name": "call-0b8e41f2", "space": "recordings",
 "completion_cause": "stopped", "started_at": "2026-12-01T10:19:16.500Z", "duration_ms": 14820,
 "tracks": [{"leg": "far", "packets": 741, "dropped": 0, "relayed": 741,
             "file": {"name": "call-0b8e41f2.far.wav", "sha256": "…", "size": 474284,
                      "media_type": "audio/wav", "url": "http://artifact_store:8094/v1/recordings/call-0b8e41f2.far.wav"}},
            {"leg": "near", …}],
 "mix": {"name": "call-0b8e41f2.mix.wav", …}}
```

A file's `url`, `media_type` and `sha256` are a [`threads`](../../threads/CONTRACT.md)
`audio` block as they are.

| `completion_cause` | Means | Files |
|---|---|---|
| `stopped` | `close` | yes |
| `success-silence` | nothing on any leg for the idle timeout (MRCP 000) | yes |
| `success-maxtime` | the recording reached its longest (MRCP 001) | yes, cut there |
| `no-input-timeout` | nothing ever arrived (MRCP 002) | none |
| `uri-failure` | the store refused one or more files (MRCP 003); `error` says which | those it took |

## 5. On the wire

Legs: **47000–47199/udp**, one port per leg while a recording lasts. They are for the box
network — a line's `listen`, a body's mouth — and are never published by the box.
`RECORDER_HOST` is the name senders reach the recorder by.
