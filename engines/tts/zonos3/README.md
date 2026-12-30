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
  -d '{"model":"zonos3","input":"Здравствуйте, это короткий тестовый звонок.","voice":"ru_vera"}'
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
GET  /v1/audio/voices → {"voices":[{"id","gender","langs":[],"native","source","licence"}]}
GET  /health → {"status","engine","voices","upstream"}
```

- `voice` is an id from `GET /v1/audio/voices`; `model` is not read.
- Output is always WAV, 16-bit mono at **44.1 kHz**, the model's own rate. 8 kHz
  for a phone line is the caller's business (speaking resamples to 48 kHz).
- `response_format` other than `wav` is a 400; OpenAI's `speed` is not read
  (upstream refuses it).
- **An answer has speech in it, or it is an error.** ZONOS3 now and then makes a
  phrase as silence (2 of ~700 short ones, UNIT-269): a clip whose peak is
  under 600 of 32767, or one under 0.2 s. Such a clip, or a "generation failed" of
  the engine's own, is made again,
  three tries in all (`ZONOS3_TRIES`), sampling differs each time; silent to the
  last, it is a 502 the caller can fall back on, not a 200 a cache would keep.
  Three tries may take three times as long, against the caller's own timeout.
  Once it made a loud low rumble instead, no voice in it (UNIT-254; the cause
  is not known, and it did not come back in 24 tries of the same phrase): a clip
  both without a pitch and dull is made again in the same way. Either alone is
  not enough, since a hushed "Shh" has no pitch and a deep voice is dull.
  Each such try is a line in the log. A text without a letter or a digit
  ("…") has nothing to say and is given as it came out.
- **A text of one or two words** is made in upstream's short-text mode: with a
  pause and a sentence after it, cut before that sentence (`docs/features.md`
  there). Alone, such a text often came out as nothing or as another word. The
  mode needs the pause tokens of `backbone-ptq-edit.gguf` and the alignment
  heads in `/models/laci_heads`; without either upstream says nothing and makes
  the word alone, so the service does not start then. It adds about 0.3 s to
  such a text. A longer one is made without the mode, as it always was. A phrase
  that came out silent is tried the other way next: three to five words may be
  made with the mode too, upstream's limit of two is raised in the Dockerfile.
- Each answer is the whole WAV. Upstream streams (`/v2/generate`, first audio
  after ~0.2 s, see below); the shared contract does not, yet.

## Voices and languages

A voice id is `<lang>_<preset>`: one of 54 presets (upstream's 27 default
voices and our 27) reading one declared language. **The voice decides the language**, as in silero: no
language field. The language picks upstream's text normalizer
(`language`: `en_us`, `fr_fr`, `pt_br`, `cmn` for en, fr, pt, zh, else the
tag itself); the model reads the rest from the text.

**English in a voice not written in Latin** (`ru_vera`, `ar_karim`, `zh_haoran`,
`ur_wyatt`…): a text whose letters are all Latin goes upstream as `en_us`, the
clip's codes in front, so the same voice says the words, with its accent. The
voice's own normalizer would spell them letter by letter. One letter of another
script and the text is the voice's own language, Latin words in it included.
Any such text is taken for English, German too; and a voice of a Latin-script
language (`pl_jan`) reads English by its own rules, since the letters do not
tell the two apart.

**Declared**: the 43 languages of the model card — en fr es de it pt nl pl ru sv
tr uk cs da fi el hu no ro sk bg zh ja ko ar he vi id th tl ms ka hi bn ta te
mr gu kn ml pa or ur. **Any other language is refused**: `lv_wyatt` is a 400
"language 'lv' is not one ZONOS3-Mini declares", not a guess in an accent.
The model card's NeMo normalization covers nine of them; the rest pass
through as written, so write numbers out in words there.

**Presets in their own language** (54: upstream's `gguf/voices/` and ours in
[`voices/`](voices/)):

| lang | voices |
|---|---|
| en | `en_cillian` (m, Irish), `en_imogen` (f, British), `en_jett` (m, energetic), `en_morgana` (f, "witch"), `en_rupert` (m, British), `en_sakura` (f, "anime"), `en_savannah` (f, American), `en_thaddeus` (m, announcer), `en_willow` (f, ASMR), `en_wyatt` (m, American) |
| fr | `fr_gaspard` (m); `fr_claire` (f): ours |
| de | `de_liesel` (f), `de_wolfgang` (m) |
| es | `es_rodrigo` (m), `es_ximena` (f) |
| it | `it_ginevra` (f), `it_lorenzo` (m) |
| pt | `pt_leonor` (f), `pt_thiago` (m) |
| hi | `hi_ananya` (f), `hi_arjun` (m) |
| te | `te_chaitanya` (m), `te_sravya` (f) |
| ko | `ko_minjun` (m), `ko_seoyeon` (f) |
| zh | `zh_haoran` (m), `zh_meilin` (f) |
| ru | `ru_pavel` (m), `ru_vera` (f): ours |
| uk | `uk_oksana` (f), `uk_taras` (m): ours |
| bg | `bg_boyan` (m), `bg_rada` (f): ours |
| pl | `pl_jan` (m), `pl_zofia` (f): ours |
| nl | `nl_daan` (m), `nl_sanne` (f): ours |
| ar | `ar_karim` (m), `ar_layla` (f): ours |
| ja | `ja_hana` (f), `ja_kenji` (m): ours |
| el | `el_eleni` (f): ours |
| he | `he_noa` (f), `he_eitan` (m): ours |
| sv | `sv_astrid` (f), `sv_nils` (m): ours |
| da | `da_freja` (f), `da_mikkel` (m): ours |
| cs | `cs_tereza` (f): ours |
| hu | `hu_ilona` (f): ours |
| ro | `ro_ioana` (f): ours |
| id | `id_dewi` (f): ours |
| tl | `tl_luz` (f): ours |

**Every other declared language** (17, tr, ur, vi… among them) has two
stand-ins: `<lang>_savannah` (f) and `<lang>_wyatt` (m), the American English
presets reading it. ZONOS3 is a cloning model and reads any declared language
in any voice, but these voices were recorded in English: expect an accent, and
on short phrases worse — route_tester heard ru, uk and bg come out as babble
with English fragments through G.711 (SNOW-71). A language with a native
preset has no stand-ins: since v0.2.0 `ru_wyatt`, `ru_savannah`, `uk_wyatt`,
`uk_savannah`, `bg_wyatt` and `bg_savannah` are gone, since v0.3.0 the same
pairs of pl, nl and ar, and since v0.6.0 those of ja, el, he, sv, da, cs, hu,
ro, id and tl (el, cs, hu, ro, id and tl have no man's voice since): a 400 "unknown voice".

**Our voices** sit in [`voices/`](voices/), one directory per language as
upstream's. Where each clip comes from and its licence is in
[`voices/NOTICE.md`](voices/NOTICE.md) and, one line each, `voices/SOURCES`,
which `GET /v1/audio/voices` reads into every voice's `source` and `licence`
(upstream's presets say `Zyphra/ZONOS3-Mini gguf/voices/`, Apache-2.0). In
short: `ru_pavel` and `ru_vera` were designed by VoxCPM2 from a description,
no person behind them; the others are 11–14 s of public-domain LibriVox
recordings. A clip without a SOURCES line fails the server's start, or, in
French, where upstream has a preset too, `check.sh`.

The serving image has neither speaker encoder nor ffmpeg, so a clip serves only
with its `.codes.npy` and `.embedding.npy` beside it, committed here.
[`encode_voices.sh`](encode_voices.sh) makes them with upstream's own encoders
(`zac-encoder-cli` + `zac-encoder.gguf` + `ssl-teacher.gguf` for the codes,
`spk-encoder-cli` + `spk-encoder.gguf` for the embedding) at the same code and
weights pins, in the Dockerfile's `encode` stage, which `docker build .` does
not reach: ~5.5 GB of encoders and ffmpeg stay out of the image. A new voice
is a clip under `voices/<Language>/` named `<Name>_<lang>_<M|F>_1`, its SOURCES
line, a run of the script, and for a new language one line in `voices.py`.

`native` in the list says which kind a voice is. The two kinds are prompted
differently (`server.py`, both overridable by env):

- a native preset in upstream's checkpoint default, **`reference`**: the
  clip's codec codes go in front of the prompt;
- a stand-in in **`embedding`**: one 192-d speaker row instead. Measured
  2026-12-06: with the English clip's codes in front, `ru_wyatt` stops after
  0.6 s of an eight-word phrase; with the embedding it speaks it whole.
  Our native presets are in `reference`, the same as upstream's; route_tester
  heard them intelligible in both modes.

Every voice's clip ships with its precomputed codes and embedding, so neither
encoder is in the image, and cloning from an uploaded clip is not offered here.

## Measured on CPU

Short phrases of 8–10 words, after one warm-up request, median of three;
TTFA on upstream's own stream inside the container, RTF = generation time /
audio time (`showcase/run.sh` prints both).

| host | voice | TTFA | RTF |
|---|---|---|---|
| workstation, Core Ultra 7 155H (22 threads, AVX2), v0.2.0 | `en_savannah` | 0.43 s | 0.45 |
| | `ru_pavel` | 0.40 s | 0.41 |
| | `ru_vera` | 0.42 s | 0.41 |
| | `uk_oksana` | 0.58 s | 0.40 |
| | `bg_boyan` | 0.60 s | 0.46 |
| | `ur_wyatt` | 0.20 s | 0.36 |
| lab host, i7-2860QM (8 threads, AVX only: `CPU=avx`), lab stack running beside it, v0.1.0 (stand-ins) | `en_savannah` | 3.97 s | 3.53 |
| | `ru_wyatt` | 2.01 s | 2.37 |
| | `bg_savannah` | 1.52 s | 2.47 |
| | `ur_wyatt` | 1.66 s | 2.50 |

Our native voices start later than the stand-ins (0.4–0.6 s against 0.2 s):
in `reference` their clip's codes, 8–14 s of them, are read before the first
frame, where a stand-in in `embedding` gives one row. The RTF is the same.

**The lab host does not keep up with speech**: RTF ≈ 2.5 means a 5-second
phrase takes 12–15 s to make, and its warm-up takes 13 s against 0.7 s here.
A live call needs an AVX2 host (any x86 since 2013) or the GPU box.

Memory: **2.0 GiB** resident on both, with the backbone, the decoder and the
warmed graph caches. Through our `/v1/audio/speech` (whole WAV) the same phrases take
1.5–2.5 s for 3–6 s of audio (RTF 0.4–0.5): the first byte is the last.

## What whisper hears

`showcase/run.sh` speaks ten phrases and has whisper (`small`) transcribe
them. For our native voices it asserts that whisper heard the text (a
character ratio ≥ 0.8 after dropping case and punctuation); the rest a person
judges. Sampling is not seeded, so the words whisper slips on change from run
to run. 2026-12-06, v0.2.0, native voices in `reference`, stand-ins in
`embedding`:

| voice | said | heard |
|---|---|---|
| `en_savannah` | Hello, this is a short test call from our network. | Hello, this is a short test call from our network. |
| `ru_pavel` | Здравствуйте, это короткий тестовый звонок из нашей сети. | Здравствуйте! Это короткий тестовый звонок из нашей сети. |
| `ru_vera` | Здравствуйте, это короткий тестовый звонок из нашей сети. | Здравствуйте, это короткий тестовый звонок из нашей сети. |
| `uk_oksana` | Добрий день, це короткий тестовий дзвінок з нашої мережі. | Добрий день! Це короткий тестовий дзвінок з нашої мережі. |
| `bg_boyan` | Здравейте, това е кратко тестово обаждане от мрежата. | Здравейте това е крадко тестово обаждане от мережата. |
| `ur_wyatt` | ہیلو، یہ ہمارے نیٹ ورک سے ایک مختصر ٹیسٹ کال ہے۔ | ہیلو یہ ہمارے نیٹورک سے ایک مختصر تیسٹ کال ہے |
| `tl_savannah` | Kumusta, ito ay isang maikling pagsubok na tawag mula sa network. | Kumusta? Ito ay isang maikling pagsubok na tawag mula sa network. |

In v0.1.0 the stand-ins read the same ru and bg phrases as "Завдавствуйте, …"
and "… Крадко Тестиво, обаждане от Мережеда". `uk_oksana` reads slowly: 7.4 s
for that phrase, where the others take 3.4–4.5 s; it is the pace of its
LibriVox reader.

### Through a phone line

The bar our native voices are held to (UNIT-211) is route_tester's: the 16
lines its director says in a call, in the voice's language, through G.711
A-law (8 kHz) and back, transcribed by whisper **large-v3** with the language
given; a line is understood at a character ratio ≥ 0.8, as above. 2026-12-15,
v0.3.0, the voices that ship, and the stand-ins they replace (v0.2.0) on the
same lines:

| voice | mean | worst line | understood |
|---|---|---|---|
| `pl_jan` | 0.99 | 0.95 | 16/16 |
| `pl_zofia` | 1.00 | 0.96 | 16/16 |
| `nl_daan` | 1.00 | 0.99 | 16/16 |
| `ar_karim` | 0.98 | 0.92 | 16/16 |
| `ar_layla` | 0.99 | 0.94 | 16/16 |
| `pl_savannah`, `pl_wyatt` (v0.2.0) | 0.94, 0.89 | 0.31, 0.39 | 15/16, 13/16 |
| `nl_savannah`, `nl_wyatt` (v0.2.0) | 0.89, 0.85 | 0.46, 0.12 | 13/16, 13/16 |
| `ar_savannah`, `ar_wyatt` (v0.2.0) | 0.61, 0.85 | 0.11, 0.32 | 4/16, 12/16 |

A stand-in fails the way route_tester heard in ru: `pl_savannah` reads
"A co dalej?" as "A kod LA's? I, I, I, I…". The native slips are a letter or
a name ("Anna" heard as "Anne").

The voices of v0.5.0 and v0.6.0 the same way, 2026-12-28, on route_tester's 33
lines a language of that day; the four men of v0.6.0 (6 lines) on our own
translation of six such lines; `nl_sanne` (v0.8.0) on the 16 Dutch lines above.
No clip that was made was silent.

| voice | mean | worst line | understood |
|---|---|---|---|
| `bg_rada` | 0.99 | 0.94 | 33/33 |
| `fr_claire` | 1.00 | 0.96 | 33/33 |
| `uk_taras` | 1.00 | 0.97 | 33/33 |
| `ja_hana` | 0.98 | 0.83 | 33/33 |
| `ja_kenji` | 1.00 | 1.00 | 6/6 |
| `el_eleni` | 0.99 | 0.88 | 33/33 |
| `he_noa` | 0.98 | 0.86 | 31/31 |
| `he_eitan` | 0.99 | 0.96 | 6/6 |
| `sv_astrid` | 1.00 | 0.95 | 33/33 |
| `sv_nils` | 0.96 | 0.74 | 5/6 |
| `da_freja` | 0.99 | 0.89 | 33/33 |
| `da_mikkel` | 1.00 | 1.00 | 6/6 |
| `cs_tereza` | 0.99 | 0.83 | 33/33 |
| `hu_ilona` | 0.97 | 0.67 | 32/33 |
| `ro_ioana` | 0.99 | 0.88 | 33/33 |
| `id_dewi` | 1.00 | 0.99 | 33/33 |
| `tl_luz` | 0.98 | 0.78 | 32/33 |
| `nl_sanne` | 1.00 | 0.99 | 16/16 |

Six voices on route_tester's full sets as of that evening, 33 lines each, on
the image with the short-text mode below:

| voice | mean | worst line | understood |
|---|---|---|---|
| `nl_sanne` | 0.99 | 0.79 | 32/33 |
| `pl_zofia` | 1.00 | 0.98 | 33/33 |
| `ar_layla` | 0.99 | 0.95 | 33/33 |
| `he_noa` | 0.97 | 0.69 | 31/33 |
| `hu_ilona` | 0.99 | 0.75 | 32/33 |
| `tl_luz` | 0.99 | 0.92 | 33/33 |

The weak spot is a word alone. The short-text mode against the same engine
without it, 2026-12-28 (UNIT-254), 12 takes each, one try, same judge:

| voice, text | silent, alone | understood, alone | silent, with the mode | understood, with the mode |
|---|---|---|---|---|
| `ru_vera` "Эх…" | 12 | 0 | 0 | 9 |
| `ru_pavel` "Эх…" | 7 | 1 | 0 | 7 |
| `he_noa` "כן?" | 0 | 0 | 0 | 12 |
| `he_noa` "ואחרי זה?" | 9 | 3 | 0 | 12 |
| `he_noa` "ואז?" | 4 | 5 | 0 | 11 |
| `zh_meilin` "是？" | 0 | 10 | 3 | 8 |
| `tl_luz` "Hello po!" | 0 | 4 | 0 | 4 |
| nine others, 108 takes | 0 | 106 | 0 | 105 |

"是？" is the one text the mode made worse, and the reason a silent try is
followed by one the other way.

Three to five words, 305 sentences of route_tester's lines in 18 languages, one
take each way: 302 understood without the mode, 300 with it, so it is not the
first choice there. But "אני מבינה
אתכם." was silent 14 times of 14 without it and understood 6 of 6 with it.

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
  at revision `2921b88`, the `HF_REV` build arg: `gguf/backbone-ptq-edit.gguf`
  (0.66 GB, Q4_0 experts / Q8_0 mixers; `backbone-ptq.gguf` with rows for the
  pause tokens), `gguf/zac-keep2.gguf` (0.45 GB
  decoder) and the 27 voices of `gguf/voices/` (`voices.txt`). Apache-2.0;
  the model card ships as `/models/MODEL_CARD.md`, the voices' own README as
  `/models/voices/README.md`. Neither says who the voice clips are or under
  what terms they were recorded beyond the repository's Apache-2.0. Our own
  27 voices are in `/models/voices/` beside them, with `SOURCES` and
  `NOTICE.md`.
- A bump of either pin is a deliberate edit: the server refuses GGUFs of
  another format generation, and both pins move together.

## Build arguments

| arg | default | |
|---|---|---|
| `CPU` | `avx2` | `avx` for hosts without AVX2 (the lab's i7-2860QM): ggml without AVX2, FMA, F16C, BMI2. The binary links ggml statically and picks no variant at run time |
| `JOBS` | `8` | compile parallelism |
| `ZONOS3_REV`, `HF_REV` | see above | the pins (`HF_REV` also pins the encoders of `encode_voices.sh`) |

## Not here

- GPU (upstream builds with `-DGGML_CUDA=ON`, ~9 GB per the survey), cloning
  from an uploaded clip, upstream's steering, accents and speech
  editing: none needed for a fixed voice per language.
- Streaming through our endpoint.

## Showcase

```bash
showcase/run.sh          # zonos3 + whisper; a silent engine answered, speaks, hears, refuses lv, measures
```
