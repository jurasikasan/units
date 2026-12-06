# piper

Piper TTS behind OpenAI's speech API: `http://<host>:8000/v1`, any OpenAI
client or a router such as LiteLLM.

```bash
docker build -t piper .
docker run -p 8000:8000 piper
curl -o hi.wav http://localhost:8000/v1/audio/speech -H 'Content-Type: application/json' \
  -d '{"model":"piper","input":"Hello there.","voice":"ljspeech"}'
```

Piper is a small non-autoregressive VITS model that runs far faster than real
time on CPU. It suits a phone line: the channel is 8 kHz G.711, so a heavier
model's quality never reaches the caller — only its latency does.

## HTTP (:8000)

```
POST /v1/audio/speech {"model","input","voice","response_format"?} → audio/wav
GET  /v1/audio/voices → {"voices":[{"id","gender","langs":[]}]}
GET  /health
```

- `voice` is the voice id from `GET /v1/audio/voices` (`denis`); `model` is not read.
- Output rate is **per voice**, read from the model's own JSON sidecar
  (`server.py:63`) — the medium Russian models are 22 050 Hz. The caller reads
  the rate out of the WAV header and resamples.
- Models are loaded once at import (`server.py:104-106`). Shelling out to the
  `piper` binary per request would reload the ONNX graph every time — invisible
  when rendering an audiobook, the entire latency budget on a call.

## Voices

Two Russian voices and one English are baked into the image at build time,
~65 MB each, downloaded from HuggingFace in the `Dockerfile` loop — so a cold
container needs no network. **Baked-in is the only way a voice gets here**:
`PIPER_MODELS_DIR` is `/models` inside the image and nothing is mounted on it.
Adding a voice is an edit of the Dockerfile's loop and a rebuild.

| id | voice | gender | dataset licence | training chain |
| -- | ----- | ------ | --------------- | -------------- |
| `denis` | [ru_RU-denis-medium](https://huggingface.co/rhasspy/piper-voices/tree/a6a610ca99eea18a5730d7db5b46ad129b80d5ac/ru/ru_RU/denis/medium) | male | CC0 | fine-tuned from rdh (nl_BE, CC0) |
| `dmitri` | [ru_RU-dmitri-medium](https://huggingface.co/rhasspy/piper-voices/tree/a6a610ca99eea18a5730d7db5b46ad129b80d5ac/ru/ru_RU/dmitri/medium) | male | CC0 | fine-tuned from hifi_tts_92 (Hi-Fi TTS reader 92, **CC BY 4.0**) |
| `ljspeech` | [en_US-ljspeech-medium](https://huggingface.co/rhasspy/piper-voices/tree/a6a610ca99eea18a5730d7db5b46ad129b80d5ac/en/en_US/ljspeech/medium) | female | public domain ([LJ Speech](https://keithito.com/LJ-Speech-Dataset/)) | trained from scratch |

Only voices whose **whole training chain** is on Piper's
[commercial-use list](https://github.com/OHF-Voice/piper1-gpl/blob/main/docs/COMMERCIAL_USE.md)
are baked in. lessac (Blizzard 2013 licence, no commercial use), irina (no
documented licence) and ruslan (CC BY-NC-SA) were dropped for that reason.
`ljspeech` replaces lessac as the English voice: it is on the list as public
domain and trained from scratch, so nothing upstream of it asks anything, it
does not depend on which retrain of a voice was downloaded, and it is female
like the lessac voice it replaces.

- **The downloads are pinned** to one piper-voices commit, the
  `PIPER_VOICES_REV` build arg. denis and dmitri qualify only in the versions
  Piper retrained off lessac in late 2026; an older copy has the same file name
  and does not qualify. Moving the pin is a deliberate edit — read the new
  MODEL_CARDs first.
- **Each voice's `MODEL_CARD` ships beside it**, as
  `/models/<loc>-<voice>-medium.MODEL_CARD`. It is the only place a voice's
  licence is stated; its `Training` section must name rdh or hifi_tts_92 for
  denis and dmitri, never lessac.
- **Attribution for `dmitri`**: its base voice is trained on reader 92 (Cori
  Samuel) of the [Hi-Fi Multi-Speaker English TTS dataset](https://www.openslr.org/109/),
  CC BY 4.0. Whoever ships audio or the model from this image credits that
  dataset.
- **GPL**: `piper-tts` is GPL-3.0, and `server.py` imports it in-process, so
  this service's image is GPL-3.0 code. Callers reach it over HTTP only.

Inside the image the id is the **second dash-separated field** of the filename
(`ru_RU-denis-medium.onnx` → `denis`, `loader.py:17`) and the language is
everything before the first underscore (`loader.py:24`). Gender comes from
the hardcoded table (`server.py:48`); `loader.py:73` would also read a
`voices.json` next to the models (written for mounted voices), but
the image ships none, so an id outside the table reports `""`.

## Known limitation (not hidden by the narrow channel)

Piper phonemizes Russian through espeak-ng, whose stress dictionary is
incomplete. Homographs and rare words get the wrong stress, and wrong stress is
perfectly audible on a phone line. Scripted phrases can carry manual `+` stress
marks; free-form LLM output would need a stress preprocessor that does not exist
here (`server.py:12-16`).

## Divergences from the other engines

- **`quality` is ignored, deliberately and documented** (`server.py:131-132`):
  in Piper low/medium/high are separate model files, so there is no per-request
  dial.
- **`/health` reports `voices` as an id → sample-rate dict** (`server.py:158-159`),
  where Silero reports a list. Nothing but a healthcheck reads it.
- **`/health` is 200 with zero voices loaded** (`server.py:156-159`). A container
  whose model directory is empty is "ok" to Docker and to a human reading the
  healthcheck, and shows up only as an empty `GET /v1/audio/voices`.
