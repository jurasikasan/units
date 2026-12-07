# engines/tts/cache_nginx

The TTS cache of [`engines/tts/cache`](../cache/) again, made from nginx's
own `proxy_cache` instead of our code: the same door both sides, so a caller
points its `TTS_URL` here instead of at the engine and changes nothing else.
Two implementations of one idea, kept side by side to choose between.

```
speaking ──TTS_URL──▶ nginx (proxy_cache, /data) ──CACHE_UPSTREAM──▶ zonos3
```

## What it does

`POST /v1/audio/speech`:

| case | answer | `X-Cache` |
|---|---|---|
| kept | the kept audio, byte for byte, upstream not asked | `HIT` |
| not kept, upstream 200 | the upstream's audio, now kept | `MISS` |
| identical requests at once | one goes upstream, the rest wait for it (`proxy_cache_lock`) and get the same bytes | `MISS`, then `HIT` |
| upstream not 200 | its status and body, nothing kept | `MISS` |
| `stream_format: "sse"`, or a body that is not one JSON object | passed upstream, nothing kept | `BYPASS` |
| body over 1 MiB | 413 | — |

**The key** is `CACHE_UPSTREAM_REVISION` and the request with its fields
sorted (`key.js`, njs): every field counts — model, voice, input, format,
speed, instructions, anything else — but key order, spaces and `\u` escapes
do not, so a warm-up list written by hand meets what a client marshals. The
text is not normalised. A number is read as a number (`1` and `1.0` are one
key).

**The store** is nginx's: files under `/data` (a volume), `CACHE_MAX_BYTES`
at most, least recently used out first, an entry unused for `CACHE_INACTIVE`
removed. It outlives a restart.

**Warm-up**: `CACHE_WARM_FILE`, one speech request per line (JSON Lines),
posted to the cache itself in the background once nginx answers. To warm
later, post the same requests to `/v1/audio/speech`; nothing else is needed.

Every other path (`GET /v1/audio/voices`, …) is the upstream's. `GET /health`
is the cache's own and does not ask the upstream.

## Against engines/tts/cache (Go)

| | Go | nginx |
|---|---|---|
| code of ours | ~500 lines of Go + tests | a config template, 40 lines of njs, a warm-up script |
| key | every field, sorted; a number as spelled | every field, sorted; a number as a number |
| identical requests at once | the waiters get the answer when it is made | the waiters look again every 0.5 s: up to half a second later |
| warm-up | a file at start, `POST …/warm` with progress on `GET …/warm` | a file at start; later, plain requests |
| new revision | old entries removed at start | old entries never hit and age out by `CACHE_INACTIVE` / size |
| streams | passed through as they come | passed whole, buffered (nginx caches only buffered answers; not live) |
| refused | not JSON → 400 of its own | not JSON → upstream judges |
| what an entry is | `<key>.audio` + `<key>.json` with what was asked, when, revision | nginx's file: header and bytes |

## Showcase

```bash
cd showcase && docker compose up --build --exit-code-from demo; docker compose down -v
```

A fake TTS that takes a second per phrase and counts its calls, the cache in
front with a warm-up file, and a demo: a miss of a second, then a hit in
under a millisecond, byte-identical, the upstream not asked; the same request
with its fields reordered and escaped is the same entry; a change of voice,
text, format, speed, instructions or model each a miss; four identical
requests at once reach the upstream once; the warm-up file's phrases are hits
on first use; a refusal and a stream pass, not kept; a body over 1 MiB 413;
the voice list passed through.

## Checks

`./check.sh`: the warm-up script parses, the manifest holds, the image
builds, nginx accepts the rendered configuration, and the showcase's demo
passes.
