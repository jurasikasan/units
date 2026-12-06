# engines/voice/sherpa

A speaker embedding of the voice in a clip: a vector that is close for two
clips of one voice, whatever was said, and far for two voices.
[3D-Speaker](https://github.com/modelscope/3D-Speaker)'s CAM++ on
[sherpa-onnx](https://github.com/k2-fsa/sherpa-onnx), CPU only, no torch.

It measures and decides nothing: whether two voices are one person, and what
is remembered of a voice, is the caller's.

## HTTP (:8097)

```
POST /v1/audio/embeddings   multipart: file (WAV), model (not read)
  → {"object":"list","data":[{"object":"embedding","index":0,"embedding":[…192 floats]}],
     "model":"3dspeaker-campplus-zh-en-16k-common-advanced","usage":{…0}}
GET  /health → {"status":"ok","model","dim"}
```

- **Shape.** OpenAI has no audio embeddings: its `/v1/embeddings` takes text.
  The request is shaped as its `/v1/audio/transcriptions` (a multipart `file`
  and `model`), the answer as its createEmbedding, so a caller reads it as any
  embedding. A router cannot pick this door by `model`; a caller names the
  engine's URL.
- **The clip** is a 16-bit PCM WAV at any rate (the model's own is 16 kHz;
  sherpa-onnx resamples), mono, or several channels averaged. Not a WAV, or
  other samples: `400` with the reason. A clip too short for the model to
  embed: `400`. Over `VOICE_MAX_UPLOAD_BYTES`: `413`.
- **The embedding** is of length 1, so the cosine of two is their dot product.
  `model` in the answer is the model that measured, whatever the request named:
  embeddings of two models are not comparable.
- One clip at a time; a 4 s clip takes about 150 ms on one core.

## Model

`3dspeaker_speech_campplus_sv_zh_en_16k-common_advanced.onnx` as sherpa-onnx
exports it: CAM++ trained by the 3D-Speaker team on a large Chinese and English
set, 16 kHz, 192 dimensions, Apache-2.0 (ModelScope
`iic/speech_campplus_sv_zh_en_16k-common_advanced`). Baked into the image,
checked by sha256, so a cold container needs no network. Another
speaker-embedding ONNX sherpa-onnx runs (WeSpeaker, NeMo's TitaNet — mind
their licences: WeSpeaker's VoxCeleb models are CC BY 4.0) can be mounted at
`VOICE_ONNX`, with its name in `VOICE_MODEL_NAME`.

What it gave on piper's four Russian voices of the time (denis, dmitri,
irina, ruslan; the last two have since left piper's image), each saying two
different sentences (the showcase, two runs; piper says a sentence a little
differently each time):

| | wideband | 8 kHz |
|---|---|---|
| one voice, two sentences | 0.78 – 0.91 | 0.73 – 0.88 |
| two voices | 0.13 – 0.43 | 0.21 – 0.43 |

Synthetic voices, so a hint of the scale and not a threshold: the model card
suggests 0.33 for verification on its own test set. A phone's band costs
distance between voices; where to draw the line is the caller's, on its own
calls.

## Config

| env | default | what |
|---|---|---|
| `VOICE_ONNX` | `/models/voice.onnx` | the model file; CAM++ is baked there |
| `VOICE_MODEL_NAME` | `3dspeaker-campplus-zh-en-16k-common-advanced` | the answer's `model` |
| `VOICE_THREADS` | `1` | onnxruntime threads per embedding |
| `VOICE_MAX_UPLOAD_BYTES` | `26214400` | 25 MiB, as the STT engine's |

## Showcase

```bash
cd showcase && docker compose up --build demo
```

Builds the engine and piper (`engines/tts/piper`); its three voices each say two
sentences (denis and dmitri in Russian, ljspeech in English), every clip is
embedded wideband and cut to 8 kHz, and the cosines are printed.

## Check

```bash
bash check.sh
```
