# zonos3

[ZONOS3-Mini](https://huggingface.co/Zyphra/ZONOS3-Mini) (Zyphra) behind
OpenAI's speech API on CPU: `http://<host>:8000/v1`. 43 languages, among them
ru, en, bg, uk, ur, bn, tl, ms, ta, ro; weights Apache-2.0, code MIT. Chosen
from the TTS survey ([`../SURVEY.md`](../SURVEY.md) §2, §7) as the widest
commercially clean engine that runs on CPU.

```bash
docker build -t zonos3 .                       # CPU=avx for a host without AVX2
docker run -p 8000:8000 zonos3
curl -o hi.wav http://localhost:8000/v1/audio/speech -H 'Content-Type: application/json' \
  -d '{"model":"zonos3","input":"Здравствуйте, это короткий тестовый звонок.","voice":"ru_wyatt"}'
```

Inside the container Zyphra's own C++/ggml server, `zonos3-server`, does the
speaking on `127.0.0.1:1919`; `server.py` starts it, waits for it, and is the
only thing exposed. Upstream already has an OpenAI-shaped `/v1/audio/speech`,
but not the contract the engines share (its voice is a `default_<sha1>` id,
there is no voice list with languages, it answers float32 PCM by default and
reads every text as US English unless told), so the adapter is ours and the
model is theirs, untouched. If `zonos3-server` exits, the container exits.

## HTTP (:8000)

```
POST /v1/audio/speech {"model","input","voice","response_format"?} → audio/wav
GET  /v1/audio/voices → {"voices":[{"id","gender","langs":[],"native"}]}
GET  /health → {"status","engine","voices","upstream"}
```

- `voice` is an id from `GET /v1/audio/voices`; `model` is not read.
- Output is always WAV, 16-bit mono at **44.1 kHz**, the model's own rate. 8 kHz
  for a phone line is the caller's business (speaking resamples to 48 kHz).
- `response_format` other than `wav` is a 400; OpenAI's `speed` is not read
  (upstream refuses it).
- Each answer is the whole WAV. Upstream streams (`/v2/generate`, first audio
  after ~0.2 s, see below); the shared contract does not, yet.

## Voices and languages

A voice id is `<lang>_<preset>`: one of upstream's 27 default voices reading
one declared language. **The voice decides the language**, as in silero: no
detection, no language field. The language picks upstream's text normalizer
(`language`: `en_us`, `fr_fr`, `pt_br`, `cmn` for en, fr, pt, zh, else the
tag itself); the model reads the rest from the text.

**Declared**: the 43 languages of the model card — en fr es de it pt nl pl ru sv
tr uk cs da fi el hu no ro sk bg zh ja ko ar he vi id th tl ms ka hi bn ta te
mr gu kn ml pa or ur. **Any other language is refused**: `lv_wyatt` is a 400
"language 'lv' is not one ZONOS3-Mini declares", not a guess in an accent.
The model card's NeMo normalization covers nine of them; the rest pass
through as written, so write numbers out in words there.

**Presets in their own language** (27, upstream's `gguf/voices/`):

| lang | voices |
|---|---|
| en | `en_cillian` (m, Irish), `en_imogen` (f, British), `en_jett` (m, energetic), `en_morgana` (f, "witch"), `en_rupert` (m, British), `en_sakura` (f, "anime"), `en_savannah` (f, American), `en_thaddeus` (m, announcer), `en_willow` (f, ASMR), `en_wyatt` (m, American) |
| fr | `fr_gaspard` (m) |
| de | `de_liesel` (f), `de_wolfgang` (m) |
| es | `es_rodrigo` (m), `es_ximena` (f) |
| it | `it_ginevra` (f), `it_lorenzo` (m) |
| pt | `pt_leonor` (f), `pt_thiago` (m) |
| hi | `hi_ananya` (f), `hi_arjun` (m) |
| te | `te_chaitanya` (m), `te_sravya` (f) |
| ko | `ko_minjun` (m), `ko_seoyeon` (f) |
| zh | `zh_haoran` (m), `zh_meilin` (f) |

**Every other declared language** (33, ru, bg, ur… among them) has two
stand-ins: `<lang>_savannah` (f) and `<lang>_wyatt` (m), the American English
presets reading it. ZONOS3 is a cloning model and reads any declared language
in any voice, but these voices were recorded in English: expect an accent.
Reference voices native to those languages are a separate question, to be
found or recorded once; a clip placed under `voices/<Language>/` becomes a
native preset of its language (a new language directory is one line in
`voices.py`).

`native` in the list says which kind a voice is. The two kinds are prompted
differently (`server.py`, both overridable by env):

- a native preset in upstream's checkpoint default, **`reference`**: the
  clip's codec codes go in front of the prompt;
- a stand-in in **`embedding`**: one 192-d speaker row instead. Measured
  2026-12-06: with the English clip's codes in front, `ru_wyatt` stops after
  0.6 s of an eight-word phrase; with the embedding it speaks it whole.

Every voice's clip ships with its precomputed codes and embedding, so neither
speaker encoder is in the image, and cloning from an uploaded clip is not
offered here.

## Measured on CPU

Short phrases of 8–10 words, after one warm-up request, median of three;
TTFA on upstream's own stream inside the container, RTF = generation time /
audio time (`showcase/run.sh` prints both).

| host | voice | TTFA | RTF |
|---|---|---|---|
| workstation, Core Ultra 7 155H (22 threads, AVX2) | `en_savannah` | 0.40 s | 0.45 |
| | `ru_wyatt` | 0.16 s | 0.30 |
| | `bg_savannah` | 0.17 s | 0.32 |
| | `ur_wyatt` | 0.19 s | 0.32 |
| lab host, i7-2860QM (8 threads, AVX only: `CPU=avx`), lab stack running beside it | `en_savannah` | 3.97 s | 3.53 |
| | `ru_wyatt` | 2.01 s | 2.37 |
| | `bg_savannah` | 1.52 s | 2.47 |
| | `ur_wyatt` | 1.66 s | 2.50 |

**The lab host does not keep up with speech**: RTF ≈ 2.5 means a 5-second
phrase takes 12–15 s to make, and its warm-up takes 13 s against 0.7 s here.
A live call needs an AVX2 host (any x86 since 2013) or the GPU box.

Memory: **2.0 GiB** resident on both, with the backbone, the decoder and the
warmed graph caches. Through our `/v1/audio/speech` (whole WAV) the same phrases take
1.5–2.5 s for 3–6 s of audio (RTF 0.4–0.5): the first byte is the last.

## What whisper hears

`showcase/run.sh` speaks five phrases and has whisper (`small`) transcribe
them; a person judges, nothing asserts it. Sampling is not seeded, so the
words whisper slips on change from run to run. 2026-12-06, stand-ins in
`embedding`:

| voice | said | heard |
|---|---|---|
| `en_savannah` | Hello, this is a short test call from our network. | Hello, this is a short test call from our network |
| `ru_wyatt` | Здравствуйте, это короткий тестовый звонок из нашей сети. | Завдавствуйте, это короткий тестовый звонок из нашей сети. |
| `bg_savannah` | Здравейте, това е кратко тестово обаждане от мрежата. | Здравейте, това е Крадко Тестиво, обаждане от Мережеда. |
| `ur_wyatt` | ہیلو، یہ ہمارے نیٹ ورک سے ایک مختصر ٹیسٹ کال ہے۔ | ہیلو یہ ہمارے نیٹ ورک سے ایک مختصر تست کال ہے |
| `tl_savannah` | Kumusta, ito ay isang maikling pagsubok na tawag mula sa network. | Kumusta ito ay isa Michaeleng Pagsubok Natawagmola sa network. |

Whether that is good enough for a call is route_tester's to say, through a
G.711 pass on its own phrases.

## Pins and licence

- **Code**: [github.com/Zyphra/ZONOS3-Mini](https://github.com/Zyphra/ZONOS3-Mini)
  at `aaa1a98` (main on 2026-12-06; no release tags), the `ZONOS3_REV` build
  arg, built from source with its `servers/ggml/ggml` and
  `third_party/zyphra-textnorm` submodules. MIT; `/licence/` holds its
  LICENSE, NOTICE and the third-party texts NOTICE names, and
  zyphra-textnorm's own (Apache-2.0 NeMo port, linked into the binary).
- **Weights**: [Zyphra/ZONOS3-Mini](https://huggingface.co/Zyphra/ZONOS3-Mini/tree/2921b8821772b0bd10a04456863d21abf9d2f283)
  at revision `2921b88`, the `HF_REV` build arg: `gguf/backbone-ptq.gguf`
  (0.66 GB, Q4_0 experts / Q8_0 mixers), `gguf/zac-keep2.gguf` (0.45 GB
  decoder) and the 27 voices of `gguf/voices/` (`voices.txt`). Apache-2.0;
  the model card ships as `/models/MODEL_CARD.md`, the voices' own README as
  `/models/voices/README.md`. Neither says who the voice clips are or under
  what terms they were recorded beyond the repository's Apache-2.0.
- A bump of either pin is a deliberate edit: the server refuses GGUFs of
  another format generation, and both pins move together.

## Build arguments

| arg | default | |
|---|---|---|
| `CPU` | `avx2` | `avx` for hosts without AVX2 (the lab's i7-2860QM): ggml without AVX2, FMA, F16C, BMI2. The binary links ggml statically and picks no variant at run time |
| `JOBS` | `8` | compile parallelism |
| `ZONOS3_REV`, `HF_REV` | see above | the pins |

## Not here

- GPU (upstream builds with `-DGGML_CUDA=ON`, ~9 GB per the survey), cloning
  from an uploaded clip, upstream's steering, accents, LACI and speech
  editing: none needed for a fixed voice per language.
- Streaming through our endpoint.

## Showcase

```bash
showcase/run.sh          # zonos3 + whisper; speaks, hears, refuses lv, measures
```
