# engines

Speech engines behind OpenAI's audio API, picture engines behind its Images
API and text embeddings behind its Embeddings API, one image each. Any OpenAI client, or
a router such as LiteLLM, talks to them as models; none of them knows about the
others or about a router.

| engine | door | what it is |
|---|---|---|
| [`tts/piper`](tts/piper/) | `POST /v1/audio/speech` | Piper VITS on CPU, fast; Russian and English voices baked in |
| [`tts/silero`](tts/silero/) | `POST /v1/audio/speech` | Silero v5 CIS base (MIT) on CPU (or Intel XPU / CUDA), 48 kHz; Russian and 19 more CIS languages, no English |
| [`tts/zonos3`](tts/zonos3/) | `POST /v1/audio/speech` | ZONOS3-Mini (Apache-2.0) on CPU through Zyphra's ggml server, 44.1 kHz; 43 languages, preset voices in ten, stand-ins in the rest |
| [`tts/cache`](tts/cache/) | `POST /v1/audio/speech` | not an engine: a lazy cache in front of one (or a router), the same API both sides, nginx's own `proxy_cache`; a phrase asked again is answered from what was kept, a warm-up file made at start |
| [`tts/silent`](tts/silent/) | `POST /v1/audio/speech` | not a voice: silence as long as the text takes to say, for a phrase nobody listens to; one voice for every language, no model |
| [`tts/voxcpm`](tts/voxcpm/) | `POST /v1/audio/speech` | VoxCPM2 on a CUDA GPU, voices cloned from mounted samples |
| [`stt/whisper`](stt/whisper/) | `POST /v1/audio/transcriptions` | faster-whisper, CPU or CUDA |
| [`images/cloudflare`](images/cloudflare/) | `POST /v1/images/generations`, `/edits` | Cloudflare Workers AI's image models (FLUX, Leonardo, SDXL), each request built from the model's schema |
| [`images/diffusers`](images/diffusers/) | `POST /v1/images/generations`, `/edits` | one diffusers pipeline (FLUX.2 klein, SDXL, ...) from mounted weights, on Intel XPU or CUDA, offline |
| [`vad/silero`](vad/silero/) | `POST /vad/{session}` | Silero VAD: speech probability per 32 ms window; its own API, OpenAI has none for this |
| [`sound/sherpa`](sound/sherpa/) | `POST /v1/audio/classifications` | the sound classes in a clip (AudioSet's 527): CED-tiny on sherpa-onnx, CPU; asked as OpenAI's transcriptions, answered as Hugging Face's audio-classification `{label, score}` items |
| [`voice/sherpa`](voice/sherpa/) | `POST /v1/audio/embeddings` | a speaker embedding of a clip: 3D-Speaker's CAM++ on sherpa-onnx, CPU; asked as OpenAI's transcriptions, answered as its embeddings, since OpenAI has no audio embeddings |
| [`text/tei`](text/tei/) | `POST /v1/embeddings` | a text's embedding, Russian and English: Hugging Face's text-embeddings-inference as it comes, paraphrase-multilingual-mpnet-base-v2 baked in, CPU, AVX is enough; nine models compared on likeness of a scene and of a deed |

What TTS exists beyond these — open models and cloud voices by language, licence and whether they plug in as config — is mapped in [`tts/SURVEY.md`](tts/SURVEY.md) (2026-12-06); it also flags which of our own voices are not commercially usable.

What the speech engines (`tts`, `stt`) share beyond OpenAI's shape:

- `GET /v1/audio/voices` → `{"voices":[{"id","gender","langs":[]}]}` — OpenAI has
  no voice list; this is ours. `voice` in a speech request is one of these ids.
- `model` is not read: an engine is one model. A router picks the engine by it.
- Speech answers `wav` only, at the engine's own rate (piper per voice, silero
  and voxcpm 48 kHz, zonos3 44.1 kHz); the caller reads the rate from the header and resamples.
- `GET /health` for healthchecks.

## Showcase

```bash
cd showcase && docker compose up --build roundtrip
```

Builds piper and whisper (CPU, `base` model), sends one English sentence to
piper and its WAV to whisper, and prints both: `said:` and `heard:`.

## Checks

Each engine has a `check.sh` (syntax, Dockerfile COPY coverage via
`check_dockerfile_copies.py`, unit tests), run from its own directory.
