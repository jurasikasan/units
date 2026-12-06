# silero

Silero TTS behind OpenAI's speech API: `http://<host>:8000/v1`. Russian and
nineteen more languages of Russia and the CIS, one model,
`v5_cis_base_nostress`. Build arg `ACCEL` picks `xpu` (Intel IPEX, also plain
CPU; the default) or `cuda`.

```bash
docker build -t silero .
docker run -p 8000:8000 -v torch_cache:/root/.cache/torch silero
curl -o hi.wav http://localhost:8000/v1/audio/speech -H 'Content-Type: application/json' \
  -d '{"model":"silero","input":"Привет.","voice":"ru_zhadyra"}'
```

48 kHz native, no reference sample, no GPU required. The ~150 ms for a short
phrase on CPU was measured on the v4 model; v5 is not measured yet.

## Licence

`v5_cis_base` and `v5_cis_base_nostress` are the only Silero TTS models
published under MIT
([LICENSE_CIS](https://github.com/snakers4/silero-models/blob/master/LICENSE_CIS));
every other Silero TTS model is non-commercial (CC BY-NC). The stress helper,
[silero-stress](https://github.com/snakers4/silero-stress) 1.5, is MIT too
(its LICENSE and PyPI metadata), with its accentor weights inside the wheel.
Nothing this engine loads is under a non-commercial licence.

**Gone with the switch:** the voices `aidar`, `baya`, `kseniya`, `xenia`,
`eugene` (`v4_ru`) and `en_0` (`v3_en`), and **English** altogether — Silero
publishes no MIT English model; piper and voxcpm speak English. A request
for an old id is a 400 `unknown voice`.

## HTTP (:8000)

```
POST /v1/audio/speech {"model","input","voice","response_format"?} → audio/wav
GET  /v1/audio/voices → {"voices":[{"id","gender","langs":[]}]}
GET  /health
```

- `voice` is the voice id from `GET /v1/audio/voices` (`ru_zhadyra`); `model`
  is not read.
- Output is always 48 kHz PCM16 mono, whatever the voice.
- Voice → language is a fixed table in `voices.py` (`build_voices`). The
  voice decides the language; there is no detection and no `lang` request
  field.

## Voices

The 31 speakers the silero-models README lists for the v5 CIS base models,
each twice: under its own id in its own language (`kaz_zhadyra`, Kazakh), and
under a `ru_` prefix in Russian (`ru_zhadyra`) — Silero ships almost every
speaker with a Russian voice, and recommends the native id for the native
language. The model itself has no `ru_anatoliy` or `ru_larisa` (its speaker
list, read 2026-12-06, has 60 ids, though its README says every speaker has a
`ru_` twin), so 60 voices. `langs` is BCP 47 like the other engines: ISO 639-1 where it
exists, ISO 639-3 otherwise (Silero's own codes are three-letter; its `erz`
is `myv` here, Erzya's ISO code).

| Language | `langs` | Voices (own language) |
|---|---|---|
| Azerbaijani | `az` | `aze_gamat` |
| Armenian | `hy` | `hye_zara` (f) |
| Bashkir | `ba` | `bak_aigul` (f), `bak_alfia` (f), `bak_alfia2` (f), `bak_miyau`, `bak_ramilia` (f) |
| Belarusian | `be` | `bel_anatoliy` (m), `bel_dmitriy` (m), `bel_larisa` (f) |
| Georgian | `ka` | `kat_vika` (f) |
| Kabardian | `kbd` | `kbd_eduard` (m) |
| Kazakh | `kk` | `kaz_zhadyra` (f), `kaz_zhazira` (f) |
| Kalmyk | `xal` | `xal_kejilgan`, `xal_kermen` (f) |
| Kyrgyz | `ky` | `kir_nurgul` (f) |
| Moksha | `mdf` | `mdf_oksana` (f) |
| Tajik | `tg` | `tgk_onaoy` (f), `tgk_safarhuja` (m) |
| Tatar | `tt` | `tat_albina` (f), `tat_marat` (m) |
| Udmurt | `udm` | `udm_bogdan` (m) |
| Uzbek | `uz` | `uzb_saida` (f) |
| Ukrainian | `uk` | `ukr_igor` (m), `ukr_roman` (m) |
| Khakas | `kjh` | `kjh_karina` (f), `kjh_sibday` |
| Chuvash | `cv` | `chv_ekaterina` (f) |
| Erzya | `myv` | `erz_alexandr` (m) |
| Yakut | `sah` | `sah_zinaida` (f) |
| Russian | `ru` | `ru_<name>` for every name above but anatoliy and larisa: `ru_gamat`, `ru_zara`, … `ru_zinaida` |

Genders are hand-annotated in `voices.py` because the engine reports none,
from the speaker's given name where it is unambiguous. `gamat`, `miyau`,
`kejilgan` and `sibday` are empty (`""`) until someone has listened to them.

At start the server checks every listed voice against the model's own
speaker list and has each speak once; a mismatch stops the start with the
voice named.

## Text and stress

- **Letters.** The text is cleaned to the voice language's alphabet (the
  "Supported alphabets" table of the silero-models README, in `text.py`):
  every letter outside it is dropped, everything else — digits, punctuation,
  `+` — stays. Azerbaijani and Uzbek take Latin and Cyrillic, Armenian and
  Georgian their own scripts. A text with no letter of the voice's language
  left — English to `ru_zhadyra` — is a 400.
- **Stress.** Silero marks stress with `+` before the stressed vowel:
  `к+ошка`. `v5_cis_base_nostress` wants it on every word in **Russian,
  Belarusian and Ukrainian** and nowhere else (silero-models README, v5 CIS
  base models). For those three, text with **no `+`** is stressed by
  silero-stress (Russian with `ё` and homographs, Ukrainian and Belarusian
  without homographs); text with **any `+`** is taken as the caller's
  stressing and spoken as sent, never stressed twice — mark every word then.
  Other languages need no marks.
- `v5_cis_base_nostress` over `v5_cis_base`: same speakers, same licence,
  but `v5_cis_base` wants stress on every word of every language, and
  silero-stress has a real accentor only for the Slavic three (the rest are
  bare dictionaries). With `_nostress`, plain text works in all twenty
  languages.

## Configuration

| Env | Default | Effect |
|---|---|---|
| `SYCL_CACHE_PERSISTENT=1`, `ZES_ENABLE_SYSMAN=1` | — | Intel XPU runtime only |
| `CUDA_VISIBLE_DEVICES`, `CUDA_DEVICE_ORDER` | — | CUDA build only |

`SILERO_SPEAKER_EN` and `SILERO_GENDER_EN` are **retired** with English:
set to anything non-empty, the server refuses to start, naming them, so a
deployment that still expects an English voice learns it at start, not as a
400 on every call.

Build arg `ACCEL` picks the base image: `xpu` (Intel IPEX, also runs on plain
CPU) or `cuda`. The device is re-probed at runtime, so the arg only decides
which torch wheel is present.

Model weights are fetched by `torch.hub` at **first start** into
`/root/.cache/torch` — mount a volume there; a cold container with no network
never becomes healthy. silero-stress's weights come with the image.

## Divergences from the other engines

- **`quality` is accepted and silently dropped.** Piper at least says in a
  comment that it ignores it; here the field simply does not appear.
- **It is the only engine that rewrites the caller's text.** Letters outside
  the voice's alphabet are dropped ("Скачайте ChatGPT" is spoken without the
  product name, with no signal to the caller), and Slavic text without `+`
  gets stress marks.
- **It is therefore the only engine whose 400 depends on the text.** If no
  letter of the voice's language is left, the answer is 400: an English
  sentence sent to `ru_zhadyra` is a 400, not an accented reading, though
  voice languages are meant to be descriptive, never a gate.
- **`/health` reports voices as a list** and names the model. Piper reports
  a dict. Nothing consumes any of it but a healthcheck.
