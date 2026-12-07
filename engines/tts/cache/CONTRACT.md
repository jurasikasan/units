# engines/tts/cache — contract

Status: v0.1.0 — whole answers cached, streams passed through, a warm-up.

## 1. What it is

A lazy cache between a caller of OpenAI's speech API and an OpenAI-shaped
TTS door (one of [`engines/tts`](../), or a router). It speaks the same API
on both sides: whoever pointed its `TTS_URL` at the engine points it at the
cache instead and changes nothing else. Speech asked once is made upstream
and kept; asked again, it is answered from what was kept, byte for byte,
without reaching the upstream.

It is for callers that say the same phrases again and again (a scenario's
fixed lines): synthesis takes seconds, and grows with calls in parallel; a
kept phrase takes a millisecond whatever the load.

## 2. `POST /v1/audio/speech`

OpenAI's request and answer. The body must be one JSON object (else 400 in
OpenAI's error shape); it is passed upstream exactly as sent.

**The key** is a sha256 of every field of the body — `model`, `voice`,
`input`, `response_format`, `speed`, `instructions`, and anything else a
caller sends, since any of them may change the audio — together with
`CACHE_UPSTREAM_REVISION`. Fields are compared with their keys sorted, so key
order and whitespace do not matter. Values are compared as sent: the text is
not normalised (case, punctuation, spaces all count), and a number keeps its
spelling (`1` and `1.0` are two keys). A field left out and the same field
at its default are two keys too. Each of these is at worst a second synthesis,
never wrong audio.

| case | answer | `X-Cache` |
|---|---|---|
| kept | the kept audio, its `Content-Type` | `hit` |
| not kept, upstream 200 | the upstream's audio, now kept | `miss` |
| an identical request already being made | the same audio, made once | `shared` |
| upstream not 200 | the upstream's status and body, nothing kept | `miss` |
| upstream unreachable or timed out | 502 | — |
| `stream_format: "sse"` | passed through as it streams, nothing kept | `bypass` |

A synthesis started goes on when its caller leaves: another may be waiting,
and the audio is kept anyway. Audio larger than the whole store is passed on
and not kept.

## 3. Warm-up

The caller knows its phrases ahead; the first use of each need not pay
either.

- `POST /v1/audio/speech/warm` — a JSON array of speech requests, each what a
  caller would POST to `/v1/audio/speech` (`stream_format: "sse"` refused).
  Answered at once, `202 {"queued", "already", "status"}`; what is not kept
  is made in the background, `CACHE_WARM_CONCURRENCY` at a time (1: a warm-up
  should not crowd out live calls).
- `CACHE_WARM_FILE` — the same array, queued at start.
- `GET /v1/audio/speech/warm` — `{"queued","already","made","failed","pending","last_error"?}`,
  counted since start. `pending: 0` means all done.

A request identical to one being warmed waits for it rather than asking
again.

## 4. The store

- `CACHE_DIR` set: one `<key>.audio` and one `<key>.json` per entry (what was
  asked, its `Content-Type`, size, when made, under which revision), written
  audio first and renamed into place, so a stop half-way leaves nothing that
  looks whole. They outlive the process; half-written ones are removed at
  start. Unset: in memory.
- `CACHE_MAX_BYTES` (default 1G): past it, the least recently used entries
  go first. The order of use survives a restart (the audio file's mtime).
- `CACHE_UPSTREAM_REVISION` names what is behind (an engine's image tag,
  `zonos3:v0.2.0`). It is part of every key, so after a new engine version
  nothing old is served; entries of any other revision are removed at start.
  Left empty, the deployer takes on clearing `CACHE_DIR` when the engine
  changes.

## 5. Everything else

- Every path not named here (`GET /v1/audio/voices`, …) goes to the upstream
  as it is.
- `GET /health` is the cache's own: `{"status","version","upstream","revision","entries","bytes","max_bytes","warm"}`.
  It does not ask the upstream.
- `Authorization` from the caller is passed upstream. A hit is served
  without asking anyone: put the cache where every caller may hear every
  phrase kept, as with the engines themselves.
