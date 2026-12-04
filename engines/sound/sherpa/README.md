# engines/sound/sherpa

The kinds of sound in a clip — speech, music, a dog, traffic, a beep, silence —
each with its score: [CED](https://github.com/RicherMans/CED)-tiny, an
AudioSet tagger of 527 classes, on
[sherpa-onnx](https://github.com/k2-fsa/sherpa-onnx), CPU only, no torch.

It names what it heard and decides nothing: that music after an answer is a
radio is the caller's.

## HTTP (:8098)

```
POST /v1/audio/classifications   multipart: file (WAV), model (not read), top_k (default 5, 1..50)
  → {"object":"list","data":[{"index":137,"label":"Music","score":0.7738}, …],
     "model":"ced-tiny-audioset"}
GET  /health → {"status":"ok","model"}
```

- **Shape.** No standard has this door. The request is shaped as OpenAI's
  `/v1/audio/transcriptions` (a multipart `file` and `model`), the items as
  Hugging Face's audio-classification output (`label`, `score`) in an
  OpenAI-style list, best first; `index` is the class's AudioSet index.
- **Scores** are each class's own, 0 to 1 (a multi-label tagger): a clip may be
  speech and music both, and a narrow class comes with its broad one (`Dog` with
  `Animal`). They do not sum to one.
- **The clip** is a 16-bit PCM WAV at any rate (the model's own is 16 kHz;
  sherpa-onnx resamples), mono, or several channels averaged. Not a WAV, or
  other samples, or a bad `top_k`: `400` with the reason. Over
  `SOUND_MAX_UPLOAD_BYTES`: `413`.
- One clip at a time; 2 s takes about 12 ms on one core.

## Model

`sherpa-onnx-ced-tiny-audio-tagging-2024-04-19`, its int8 file (6 MB): CED-tiny
by Xiaomi (Dinkel et al., *CED: Consistent ensemble distillation for audio
tagging*), 5.5M parameters, 48.1 mAP on AudioSet, Apache-2.0. The class names
are AudioSet's ontology (Google, CC BY-SA 4.0). Baked into the image, checked
by sha256, so a cold container needs no network. Another tagger sherpa-onnx runs
(the larger CEDs, a zipformer) can be mounted at `SOUND_ONNX` with its labels
at `SOUND_LABELS`.

Trained on 10 s clips: on 1 s it wavers (a dog came out music, turkey, fowl in
turn), on 2 s it settles. What it gave the showcase's clips, all made there or
said by piper, 2 s each:

| clip | wideband | 8 kHz |
|---|---|---|
| a chord tune | Music 0.77, Synthesizer 0.18 | Music 0.78, Synthesizer 0.26 |
| a 1 kHz sine | Sine wave 0.51, Beep 0.38 | Sine wave 0.50, Beep 0.40 |
| white noise | White noise 0.29, Static 0.18 | Waterfall 0.28, White noise 0.08 |
| silence | Silence 0.67 | Silence 0.67 |
| piper speech | Speech synthesizer 0.81, Speech 0.49 | Speech synthesizer 0.78, Speech 0.62 |

It tells piper's voice for a synthesizer, and wideband noise loses its name in
the phone's band; one run, synthetic clips, so a hint of the scale and not a
threshold.

## Config

| env | default | what |
|---|---|---|
| `SOUND_ONNX` | `/models/model.int8.onnx` | the model file; CED-tiny is baked there |
| `SOUND_LABELS` | `/models/class_labels_indices.csv` | its class names |
| `SOUND_MODEL_NAME` | `ced-tiny-audioset` | the answer's `model` |
| `SOUND_THREADS` | `1` | onnxruntime threads per clip |
| `SOUND_MAX_UPLOAD_BYTES` | `26214400` | 25 MiB |

## Showcase

```bash
cd showcase && docker compose up --build demo
```

Builds the engine and piper (`engines/tts/piper`); a chord tune, a beep, white
noise, silence and a sentence piper says, each classified wideband and cut to
8 kHz, the top three printed.

## Check

```bash
bash check.sh
```
