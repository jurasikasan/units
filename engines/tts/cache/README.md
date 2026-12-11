# engines/tts/cache

A lazy cache in front of an OpenAI-shaped TTS door, made from nginx's own
`proxy_cache`: the same door both sides, so a caller points its `TTS_URL`
here instead of at the engine and changes nothing else. A phrase asked
again is answered from what was kept, in a millisecond, without reaching the
upstream; a scenario's phrases can be made ahead at start.

For callers that say the same phrases again and again (route_tester's
scripted lines): synthesis takes seconds and grows with calls in parallel.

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

**The upstream's address** is looked up per request, not once at start:
nginx asks `CACHE_RESOLVER` (by default the container's own DNS from
`/etc/resolv.conf`, Docker's embedded one in compose) and keeps the answer
for `CACHE_RESOLVER_VALID` (10 s). An engine restarted with a new address is
found within that, the cache not restarted.

## Limits, as nginx has them

- Identical requests at once: the waiters look again every 0.5 s, so they
  get the audio up to half a second after it is made.
- A stream (`stream_format: "sse"`) is passed whole, buffered, not live:
  nginx caches only buffered answers. The engines here stream nothing.
- A new `CACHE_UPSTREAM_REVISION` makes every old entry miss; the old
  files are not removed at once but age out by `CACHE_INACTIVE` and size.
- The upstream's name goes to DNS, not `/etc/hosts`: a name only in the
  hosts file is not found; give an address or a name DNS knows.
- Warm-up has no progress of its own; the log says when it is done.
- The key is the request's JSON, not what it means: a field left out and
  the same field at its default are two entries. At worst a second
  synthesis, never wrong audio.

A first version of this unit was our own Go (UNIT-191, commit 1221b8e); it
was dropped for this one, with the differences above as the price.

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
