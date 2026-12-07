# engines/tts/cache

A lazy cache in front of an OpenAI-shaped TTS door: the same speech asked
twice is made once. `POST /v1/audio/speech` is answered from what was made
before (`X-Cache: hit`, a millisecond), otherwise asked of the upstream, kept
and returned (`miss`). A warm-up list — at start from a file, or posted —
makes a scenario's phrases ahead, so their first use is a hit too. Every
other path is the upstream's. Callers do not know it is there: point
speaking's `TTS_URL` at it instead of at the engine.

What makes a key, what is kept, how streams and refusals pass:
[CONTRACT.md](CONTRACT.md). Configuration: [unit.yaml](unit.yaml).

```
speaking ──TTS_URL──▶ cache ──CACHE_UPSTREAM──▶ zonos3
                        │
                    CACHE_DIR (a volume), LRU to CACHE_MAX_BYTES
```

Set `CACHE_UPSTREAM_REVISION` to the engine's image tag: a new engine
version then misses everything old instead of serving it.

## Showcase

```bash
cd showcase && docker compose up --build --exit-code-from demo; docker compose down -v
```

A fake TTS that takes a second per phrase and counts its calls, the cache in
front with a warm-up file, and a demo that shows: a miss of a second then a
hit in under a millisecond, byte-identical; a change of voice, text, format,
speed, instructions or model each a miss; the warm-up file's phrases and a
posted warm-up list hits on first use; the upstream's 400 passed and not
kept; a stream passed through; the voice list passed through; and the
upstream's count of what reached it.

What a new revision and a restart do (old entries removed, kept ones
loaded) is in the tests, not the showcase.

## Checks

```bash
./check.sh
```

Build, vet, gofmt, the manifest, and the tests: each field that changes the
audio changes the key, a revision change misses, a second request is
byte-identical without reaching the upstream, identical requests at once are
made once, refusals and streams are not kept, LRU eviction, entries on disk
outlive the process.
