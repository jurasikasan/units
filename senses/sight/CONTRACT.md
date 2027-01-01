# sight — contract

The sense of sight. Whoever drives it opens a session and gets a port for video and a URL for words
and single pictures. It notices that the scene changed, has it put into words by a vision model,
keeps the pictures, and tells what was seen and when. It decides nothing about it, tracks nothing,
and does not know which device sends.

```
 RTP H.264 ─▶ video_in ─▶ ┌───────┐ ─▶ sight_events     start-of-input, recognition-complete
 SenML ─────▶ sight_in ─▶ │ sight │ ─▶ artifact_store   the pictures told of
                          └───────┘ ─▶ VISION_URL       a picture, asked for its words
```

## 2. Tools

MCP over streamable HTTP, stateless, on `/mcp`, as the server `sight`. `_meta.traceparent` of `open` is
on every event of the session.

### 2.1 `open` → `session_id`, `video_in`, `sight_in`

All arguments are optional; for those with a variable, §5 has what it means and its default.

| Argument | Meaning |
|---|---|
| `recognize` | a list; only `["scene"]`, the default: the scene in words and the text read in it |
| `language` | ISO 639-1: what the model is asked to answer in, and `language` of every recognition. Absent: the model's choice |
| `vision_model` | instead of `VISION_MODEL` |
| `vision_prompt` | instead of sight's own prompt. The answer must keep its shape: the scene, then a line `Read: …` when something can be read |
| `describe_every_ms` | instead of `SIGHT_DESCRIBE_EVERY`; `0` is as absent |
| `change_threshold` | instead of `SIGHT_CHANGE_THRESHOLD`; `0` is as absent |
| `idle_timeout_ms` | instead of `SIGHT_IDLE_TIMEOUT`; `0`: never |

```json
{"session_id": "sg-7d02c1aa", "video_in": "sight:45000", "sight_in": "http://sight:8080/in/sg-7d02c1aa"}
```

### 2.2 `close(session_id)` → `ok`

Takes no more input, sees what it got to the end, describes a change still waiting for its words, and
answers once `session-closed` is out. Closing a closed session is `ok`, with no second event. A session
that gets no packet of its stream and no pack for its idle timeout closes by itself. Sessions live in
memory: after a restart there are none.

### 2.3 Error codes

A tool error's text begins with one:

| Code | When |
|---|---|
| `capacity` | `SIGHT_MAX_SESSIONS` are open, or no port pair is free |
| `unsupported_recognizer` | `recognize` names another |
| `unknown_session` | no such session |
| `bad_argument` | a time below zero, `change_threshold` outside 0–1 |

## 3. Events

`sight_events`, [`contracts/events.md`](../../contracts/events.md); `ce_source` `/senses/sight`, `ce_subject` the
session, in `data` as `session_id` too.

| `ce_type` | When | `data` |
|---|---|---|
| `sightrecog.start-of-input` | the stream's picture changed, its first one always; or a single frame came | `request_id`, `input_type`, `started_at`, `clock`, `frame` \| `frame_error`, `source`? |
| `sightrecog.recognition-complete` | it is in words | `request_id`, `completion_cause`, `input_type`, `text`, `read`, `language`, `started_at`, `ended_at`; of a picture `clock`, `frame` \| `frame_error`; `source`?, `is_state`?, `visit`? |
| `sightrecog.session-closed` | the last event of every session | `reason`: `closed` \| `idle` |

| Field | Meaning |
|---|---|
| `input_type` | `video`, a picture of the stream; `frame`, a single one; `description`, `read`: words |
| `text`, `read` | the scene in words; the text read in it, as written. Either may be empty |
| `completion_cause` | `success`; `no-match`: the model said nothing; `recognizer-error`: it failed, both texts are empty |
| `started_at`, `ended_at` | when the picture that changed was, and the one described: the same one, unless the limit below held it. Of words, both are their time. Always the input's own time; `ce_time` is when it was told |
| `clock` | what placed the picture in time: `rtcp-sr`, the sender's report; `first-packet`, the arrival of the stream's first packet; `senml`, a single frame's own time |
| `source`, `is_state`, `visit` | of what came on `sight_in` only (§4.2) |

Every `start-of-input` is followed by exactly one `recognition-complete` of the same `request_id`, before
`session-closed`. Words have no `start-of-input`. Changes of the stream come in order and do not overlap;
what comes on `sight_in` is told in the order sent, and may fall between the two events of a change.
Between the two inputs no order is promised.

### Frames

The picture that changed and the one described are put to artifact_store as JPEG, in
`SIGHT_ARTIFACT_SPACE`, and named in the events. When they are one picture, both events name one file.

```json
"frame": {"sha256": "9f2c…", "space": "sight", "name": "sg-7d02c1aa.obs-41aa09e2.change.jpg",
          "content_type": "image/jpeg", "at": "2026-11-27T21:00:12.500Z"}
```

`at` is the picture's time; the other name ends in `.described.jpg`. The bytes are read by
`GET /v1/_sha256/{sha256}` there, for as long as the store's `RETENTION` of that space says
(artifact_store CONTRACT §5). A put that fails, or takes over 15 s, loses no event: it goes out with
`frame_error`, why, instead of `frame`, and the picture is described all the same.

### Change and the rate limit

- One decoded picture per `SIGHT_SAMPLE_EVERY` is looked at. While a description runs only the
  latest waits.
- It is a change when its mean grey difference from the picture **last described** is
  `SIGHT_CHANGE_THRESHOLD` or more: a slow change adds up.
- There is at most one description per `SIGHT_DESCRIBE_EVERY` of the stream's own time. A change within
  it is told at once, and described by the first picture past it, or at `close`.
- A failed description counts as one.

Single frames are outside all of this.

## 4. Input

### 4.1 `video_in`: RTP video

RTP to the port given, an even one; RTCP to the port above it, or on the same one (RFC 5761).

| | |
|---|---|
| Payload | H.264 (RFC 6184), packetization mode 0 or 1, any dynamic payload type (96–127). SPS and PPS in band: ffmpeg needs `-bsf:v dump_extra` for a source that has them only in its SDP |
| Who sends | the first packet of such a type with a non-zero SSRC owns the port; any other SSRC or payload type is dropped |
| Loss | a missing packet is waited for 100 ms. After a loss nothing is seen until the next IDR, and none is asked for: send one every few seconds. The stream is seen from its first IDR |
| Time | the RTP timestamp, placed by the sender's latest RTCP report; before one has come, by the arrival of the first packet |

It is decoded by an `ffmpeg` process per stream, not a library, so that a decoder's crash is one stream's;
it starts again at the next IDR. Where ffmpeg cannot start, video is not seen and no event says so;
`sight_in` still works. The image has ffmpeg.

### 4.2 `sight_in`: words and single frames

`POST {sight_in}` with a SenML pack (RFC 8428), `application/senml+json` (`application/json` is taken too), at
most 16 MiB. A record is known by the last segment of its name (`bn` + `n`, after `:`, `/` or `.`); what is
before it is its sender, `source` in the events.

| `n` | Value | Told as |
|---|---|---|
| `description` | `vs`: the scene in words | `recognition-complete`, in `text` |
| `read` | `vs`: text read | `recognition-complete`, in `read` |
| `frame` | `vd`: a JPEG or PNG, base64url | `start-of-input`, then `recognition-complete` |

```json
[{"bn": "urn:dev:dungeon:", "bt": 1795813200, "n": "description", "t": 14, "vs": "Torchlight flickers on wet walls."},
 {"n": "read", "t": 15.25, "vs": "BEWARE THE STAIRS"}]
```

- **Words with their picture are its description.** When a pack has one `frame` of a source and at most
  one `description` and one `read` of it, in any order, they are one observation, the frame's: the words
  are its `text` and `read`, and the model is not asked. With more of any, nothing is paired: each frame
  is described by the model, and the words are told apart.
- **A frame is seen each time it is sent**, the same one too. The model is not asked again about the same
  bytes, among the session's last 64 it described.
- **`is_state`** (`true`: it tells what is there, not what happened) and **`visit`** (a string) are fields
  of a record beside SenML's, passed on as they came in its `recognition-complete`.
  Words paired with a frame take the frame's.
- **Time** is SenML's, `bt` + `t`: absolute, or, below 2^28, relative to the pack's arrival. None is the
  arrival. Kept to the millisecond.

A pack is taken whole or not at all. Errors are `{"error": "<code>: …"}`:

| Answer | When |
|---|---|
| `202` `{"accepted": n}` | taken; `n` its records |
| `400` `bad_input` | an empty pack, another name, no words, a `vd` that is no JPEG or PNG, a field ending in `_` |
| `413`, `415` `bad_input` | too large; another `Content-Type` |
| `404` `unknown_session`, `410` `closed` | open another |
| `503` `busy`, `Retry-After` | 16 packs are waiting |

## 5. Limits and config

| Variable | Meaning | Default |
|---|---|---|
| `REDIS_ADDR` | where `sight_events` is | required |
| `PORT` | MCP, `sight_in`, health | `8080` |
| `VISION_URL` | an OpenAI-shaped base, a router's or an engine's: `POST /chat/completions` with an image | `http://litellm:4000/v1` |
| `VISION_KEY` | its bearer | none |
| `VISION_MODEL` | OpenAI's `model` | `vision` |
| `SIGHT_VISION_TIMEOUT` | how long a description may take; a put too, when under 15 s | `60s` |
| `SIGHT_CHANGE_THRESHOLD` | the mean grey difference, 0–1, that is a change | `0.06` |
| `SIGHT_DESCRIBE_EVERY` | at most one description of the stream in this much of its time; `0`: no limit | `10s` |
| `SIGHT_SAMPLE_EVERY` | at most one picture looked at in this much of its time; `0`: every one | `500ms` |
| `SIGHT_MAX_SESSIONS` | sessions at once | `4` |
| `SIGHT_IDLE_TIMEOUT` | how long without input closes a session; `0` is the default, only `open` can say never | `2m` |
| `SIGHT_IN_URL` | the base of `sight_in` | `http://sight:8080` |
| `VIDEO_IN_HOST` | the host of `video_in` | `sight` |
| `VIDEO_IN_PORT_MIN`, `VIDEO_IN_PORT_MAX` | its UDP ports, two to a session | `45000`, `45199` |
| `SIGHT_FFMPEG` | the ffmpeg binary | `ffmpeg` |
| `ARTIFACT_URL` | artifact_store | `http://artifact_store:8094` |
| `SIGHT_ARTIFACT_SPACE` | the space frames are put in | `sight` |

A number or a duration that cannot be read is logged, and the default used.
`GET /health`: `{"status": "ok", "version"}`.

## 6. Not taken

RTSP, WebRTC and WHIP: a device ends those and sends RTP. VP8 and RTP/JPEG. A camera's own detections
(ONVIF). What changed, which objects and where in the picture are not told.

## 7. Vocabulary

The events are MRCPv2's recognizer's (RFC 6787 §9), as hearing's are, under a resource of sight's own,
`sightrecog`: who reads hearing reads sight. ONVIF's topics are properties that turn true and false and
have nothing for a scene in words, so they are not used. `frame`, `clock`, `session-closed` and the values
of `input_type` are not MRCP's.
