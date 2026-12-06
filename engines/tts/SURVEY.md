# Text-to-speech, mapped by language, licence and reach

**State as of 2026-12-06.** Sources were read on that date unless a row says otherwise. This is research, not a promise and not a recommendation for any consumer.

Every language in the probe set has at least one commercially usable text-to-speech option today, and most have one both self-hosted and in the cloud. For Yoruba and Hausa there is barely one. Most cloud options, and most of the strong open models, are reached through one OpenAI-shaped provider switch with config alone: LiteLLM routes Azure, Google (Chirp 3 HD and Gemini), Polly, ElevenLabs, MiniMax and Mistral. vLLM-Omni, LocalAI and Kokoro-FastAPI put `/v1/audio/speech` in front of Qwen3-TTS, CosyVoice3, Chatterbox, VoxCPM2, Kokoro, Piper and others. Two findings matter most for units itself. First, **two of the three engines units carries are, as deployed, mostly non-commercial**. Silero's `v4_ru`/`v3_en` models are CC BY-NC(-SA). Piper's English voice `lessac` and two of its four Russian voices cannot be used commercially. Only VoxCPM2 (Apache-2.0) is clean. Second, **OpenAI's own speech models shut down on 2027-01-06**, which we confirmed on OpenAI's deprecations page. The `/v1/audio/speech` shape survives as an interface other providers implement, but OpenAI as a provider behind it does not. The real gaps sit in the long tail. **Yoruba** has no commercial self-hosted model outside Bible-domain CC-BY-SA voices, and ElevenLabs v3 is its only config-only cloud. **Hausa** is in the same position, with Gemini 3.8 Flash TTS added in the cloud. **Egyptian, Gulf and Iraqi Arabic** exist only in the cloud for commercial use, because the one open model covering them, OmniVoice, is non-commercial. Quality evidence is English-centric. Below the top ~10 languages, the only public signal is self-reported intelligibility (WER/CER), not naturalness.

**How to read this.** Each table records what the publisher's own page said on 2026-12-06. "Commercial" means what the licence text says. It is not legal advice. *Weights* and *code* licences are given separately, because the most common trap is permissive code with non-commercial weights. **Reach** has three values. *config* means LiteLLM routes the provider natively, or the provider or server speaks the OpenAI `/v1/audio/speech` shape, so it plugs into `abilities/speaking` without code. *dev* means it needs an adapter, whether cloud or self-hosted. *(dev?)* means the docs do not settle it. A declared language is a publisher's claim, not a quality measurement. Claims the research could not confirm from a primary source are marked **(unverified)**. Narrowband / 8 kHz telephony quality is **out of scope**: the phone line flattens differences between engines, and no public study measures it (§7).

---

## Two claims checked against primary sources

| Claim | Result | Source |
|---|---|---|
| (a) OpenAI `tts-1`, `tts-1-hd` and `gpt-4o-mini-tts` shut down on 2027-01-06 | **Confirmed.** The deprecations page lists all three under "Upcoming deprecations": notice "Oct 1, 2026", shutdown "Jan 6, 2027", replacement `gpt-realtime-2.1-mini`. The `gpt-4o-mini-tts` row covers snapshots `-2025-03-20` and `-2025-12-15`. `/v1/audio/speech` itself has no endpoint deprecation entry. The TTS guide says the replacement is not served on `/v1/audio/speech` | [OpenAI deprecations](https://developers.openai.com/api/docs/deprecations) (moved from platform.openai.com); [OpenAI TTS guide](https://developers.openai.com/api/docs/guides/text-to-speech) |
| (b) Gemini 3.8 Flash TTS supports Urdu, Ukrainian and Yoruba | **Not supported, confirmed absent.** The language table on the Gemini API speech-generation page has no Urdu, Ukrainian or Yoruba row (we re-read it row by row). Hausa and Bangla are listed for both Flash and Flash-Lite. Swahili and Lithuanian are Flash-only. Google's *Cloud* TTS Gemini page, a different product surface with the 2.5 models, does list uk-UA as GA | [Gemini speech generation](https://aistudio.google.com/docs/speech-generation) (moved from ai.google.dev); [Cloud TTS Gemini](https://docs.cloud.google.com/text-to-speech/docs/gemini-tts) |

---

## 1. Units' own engines: only VoxCPM2 is clean as deployed

**Since fixed** (2026-12-06): piper bakes only denis, dmitri and en_US-ljspeech, pinned to a piper-voices commit, each with its MODEL_CARD (UNIT-188); silero loads only the MIT `v5_cis_base_nostress`, 60 voices in Russian and 19 more CIS languages, no English (UNIT-189). The tables below record what the survey found before those changes.

| Engine as units runs it | Code licence | Weights / voices licence | Commercial as deployed | What is commercially available in the same family | Reach today |
|---|---|---|---|---|---|
| **Piper** `piper-tts==1.8.0` (OHF-Voice/piper1-gpl). The MIT rhasspy/piper was archived on 2025-10-06 | **GPL-3.0-or-later**, embeds espeak-ng ([PyPI](https://pypi.org/pypi/piper-tts/json), [repo](https://github.com/OHF-Voice/piper1-gpl)) | Per voice, from its dataset chain. Piper grants none itself ([LICENSING.md](https://github.com/OHF-Voice/piper1-gpl/blob/main/docs/LICENSING.md)) | **Partly** (see voice table) | 20 probe languages have a voice whose whole chain is commercial ([COMMERCIAL_USE.md](https://github.com/OHF-Voice/piper1-gpl/blob/main/docs/COMMERCIAL_USE.md)) | units' own server. Piper's own HTTP server is not OpenAI-shaped ([API_HTTP.md](https://github.com/OHF-Voice/piper1-gpl/blob/main/docs/API_HTTP.md)). Speaches and LocalAI serve Piper OpenAI-style (config) |
| **Silero** `v4_ru` (aidar, baya, kseniya, xenia, eugene) + `v3_en` (`en_0`) | Repo LICENSE is CC BY-NC-SA 4.0. The README badge says CC BY-NC 4.0, which conflicts ([LICENSE](https://github.com/snakers4/silero-models/blob/master/LICENSE), [README](https://github.com/snakers4/silero-models#licence)) | Same NC licence for all models except `v5_cis_base` | **No** | `v5_cis_base` / `_nostress` is **MIT** ([LICENSE_CIS](https://github.com/snakers4/silero-models/blob/master/LICENSE_CIS)). It covers ru, uk, uz, kk, ky and 15 more CIS languages, needs stress-marked input and has a different speaker set ([README](https://github.com/snakers4/silero-models#v5-cis-base-models)). No commercial licence offer or price was found | units' own server. No OpenAI-compatible Silero server was found (dev) |
| **VoxCPM2** `voxcpm==2.0.3` | Apache-2.0 | Apache-2.0, "free for commercial use" ([HF card](https://huggingface.co/openbmb/VoxCPM2)) | **Yes**. The card forbids impersonation, fraud and disinformation and asks that output be labelled | n/a | units' own server. `vllm serve openbmb/VoxCPM2 --omni` exposes `/v1/audio/speech` (config) ([repo](https://github.com/OpenBMB/VoxCPM)) |

**The Piper voices units bakes in.** The Dockerfile pulls five `medium` voices from `piper-voices` `main` at build time.

| Voice | Dataset / base | Commercial | Source |
|---|---|---|---|
| ru_RU-denis | CC0 on the rdh base (CC0) | **Yes** (retrained late 2026) | [card](https://huggingface.co/rhasspy/piper-voices/blob/main/ru/ru_RU/denis/medium/MODEL_CARD) |
| ru_RU-dmitri | CC0 on hifi_tts_92 (CC BY 4.0) | **Yes, with attribution** to Hi-Fi TTS | [card](https://huggingface.co/rhasspy/piper-voices/blob/main/ru/ru_RU/dmitri/medium/MODEL_CARD) |
| ru_RU-irina | RHVoice, licence "Unknown", lessac base | **No** | [card](https://huggingface.co/rhasspy/piper-voices/blob/main/ru/ru_RU/irina/medium/MODEL_CARD) |
| ru_RU-ruslan | RUSLAN CC BY-NC-SA, lessac base | **No** | [card](https://huggingface.co/rhasspy/piper-voices/blob/main/ru/ru_RU/ruslan/medium/MODEL_CARD) |
| en_US-lessac | Blizzard 2013, which bars "any commercial purpose" | **No** | [card](https://huggingface.co/rhasspy/piper-voices/blob/main/en/en_US/lessac/medium/MODEL_CARD), [licence](https://www.cstr.ed.ac.uk/projects/blizzard/2013/lessac_blizzard2013/license.html) |

Piper voices only qualify for commercial use in their versions retrained after 2026-11-09 ("a copy downloaded before the retrain … does not qualify") ([COMMERCIAL_USE.md](https://github.com/OHF-Voice/piper1-gpl/blob/main/docs/COMMERCIAL_USE.md), [commit log](https://huggingface.co/rhasspy/piper-voices/commits/main)). An image built on 2026-11-29 holds the retrained denis and dmitri (their configs carry `phoneme_counts`). Because the build is unpinned, a rebuild takes whatever `main` holds at that moment. Piper also asks redistributors to ship each voice's `MODEL_CARD`, because `.onnx.json` carries no licensing information, and units' Dockerfile does not fetch it. The HF repo metadata tag "mit" does not cover voice rights ([LICENSING.md](https://github.com/OHF-Voice/piper1-gpl/blob/main/docs/LICENSING.md)). Commercially clean English replacements in the same catalogue: en-US joe, mike, kathleen-medium, hifi_tts_92 and ljspeech; en-GB alba, vctk and cori.

**GPL note.** Callers reaching the Piper container over HTTP are separate works ([GPL FAQ](https://www.gnu.org/licenses/gpl-faq.html#MereAggregation)). units' `server.py` imports `piper` in-process, so a *distributed* image or that code falls under GPL-3.0. This is inference, not legal advice.

**VoxCPM2 facts.** 2B parameters, 48 kHz output, ~8 GB VRAM, CUDA ≥ 12. RTF ~0.30 on an RTX 4090 (~0.13 with Nano-vLLM). It does voice design from text, cloning from a short clip, and LoRA from 5–10 minutes of audio. It officially covers 30 languages plus 9 Chinese dialects, Cantonese among them ([HF card](https://huggingface.co/openbmb/VoxCPM2)). On the MiniMax multilingual test the vendor reports these WERs: de 0.68, tr 0.82, nl 0.91, zh 1.14, pl 1.14, es 1.44, it 1.56, pt 1.94, ru 3.63, ja 4.63. Weak spots: ar 13.0, hi 19.7, yue 38.6, plus the unofficial uk 6.3 and ro 21.6 ([README, Performance](https://github.com/OpenBMB/VoxCPM#-performance), vendor-reported). One open question is units-side: where the narrator reference samples used for cloning come from and what licence they carry. A cloned voice inherits its sample's rights.

---

## 2. Self-hosted open models: permissive code often hides non-commercial weights

Weights column: **Y** = commercial; **C** = commercial with a ceiling or condition; **N** = non-commercial. "Probe" = how many of the 35 probe languages the publisher declares. AA = Artificial Analysis Speech Arena Elo, read 2026-12-06 ([leaderboard](https://artificialanalysis.ai/text-to-speech/leaderboard)). Sources are the HF model cards linked per row.

| Model | Weights licence | W | Probe languages (declared) | Runs on | TTFA / speed (published) | Cloning | AA Elo | OpenAI-shaped server (config) |
|---|---|---|---|---|---|---|---|---|
| [ZONOS3-Mini](https://huggingface.co/Zyphra/ZONOS3-Mini) (2026-11) | Apache-2.0 (code MIT) | Y | 25 of 43 incl. ur, bg, bn, tl, ms, ta, ro, uk, da, no. Lacks lv, sw, ky, uz, yue, kk, si, lt, ha, yo | CUDA (~9 GB), MLX, **C++/ggml on CPU**, WebGPU | not extracted | Yes | not yet rated | **Built in** ([README](https://github.com/Zyphra/ZONOS3-Mini)) |
| [Supertonic 3](https://huggingface.co/Supertone/supertonic-3) | OpenRAIL-M (use restrictions, not read in full) | Y (with AUP) | 20 incl. lv, lt, bg, ro, uk, ar, hi | **CPU**, ONNX, ~99M parameters | chart only | Presets only | – | LocalAI `supertonic`; packaged in sherpa-onnx |
| [Chatterbox Multilingual V3](https://huggingface.co/ResembleAI/chatterbox) | MIT. Output carries the Perth watermark | Y | 19 incl. sw, ms, no, da, sv, ar, hi | GPU (0.5B) | – | Yes | 1022 | vLLM-Omni, LocalAI, [Chatterbox-TTS-Server](https://github.com/devnen/Chatterbox-TTS-Server) (MIT) |
| [Qwen3-TTS](https://huggingface.co/Qwen/Qwen3-TTS-12Hz-1.7B-Base) 0.6B/1.7B | Apache-2.0 | Y | 9: zh, en, ja, de, fr, ru, pt, es, it | GPU; CPU port in LocalAI | "first packet after a single character" (no number) | 3-second clone; voice design | – (AA entries are the cloud API) | vLLM-Omni, LocalAI |
| [Fun-CosyVoice3-0.5B](https://huggingface.co/FunAudioLLM/Fun-CosyVoice3-0.5B-2512) | Apache-2.0 | Y | 8 + Cantonese ("Guangdong" dialect) | GPU | "as low as 150ms" | Yes | – | vLLM-Omni (cloning only) |
| [Kokoro-82M](https://huggingface.co/hexgrad/Kokoro-82M) | Apache-2.0 | Y | 8: en-US/GB, ja, zh, es, fr, hi, it, pt-BR. Non-English is thin ([VOICES.md](https://huggingface.co/hexgrad/Kokoro-82M/blob/main/VOICES.md)) | **CPU** | – | No | 1060 | [Kokoro-FastAPI](https://github.com/remsky/Kokoro-FastAPI), [Speaches](https://github.com/speaches-ai/speaches), LocalAI |
| [Ming-3.0-tts 0.5B](https://huggingface.co/inclusionAI/Ming-3.0-tts-0.5B) | MIT | Y | 6: zh, en, de, es, fr, ja | GPU | – | – | **1180 (best fully permissive)** | vLLM-Omni (supported-models list) |
| [MOSS-TTSD v1.0](https://huggingface.co/OpenMOSS-Team/MOSS-TTSD-v1.0) | Apache-2.0 | Y | 14 | GPU; CPU port | – | Yes (dialogue) | – | vLLM-Omni (MOSS-TTS-Nano), LocalAI |
| [Confucius4-TTS](https://huggingface.co/netease-youdao/Confucius4-TTS) | Apache-2.0 | Y | 10 incl. ms | GPU | – | – | – | vLLM-Omni (supported-models list) |
| [Magpie-TTS Multilingual 357M](https://huggingface.co/nvidia/magpie_tts_multilingual_357m) | NVIDIA Open Model License, "ready for commercial use" | Y | 10 incl. ar, hi | GPU (NeMo); CPU port | – | No (5 fixed voices) | 1064 | LocalAI |
| [Indic Parler-TTS](https://huggingface.co/ai4bharat/indic-parler-tts) | Apache-2.0 (gated). IIT Madras data lineage unverified | Y | ur, bn, hi, ta, en | GPU / CPU | – | Described voice | – | none found (dev) |
| [maya2-native](https://huggingface.co/maya-research/maya2-native) | Apache-2.0 | Y | bn, hi, ta, en (+8 Indic) | GPU (2.5B) | streaming | Yes | – | Its own engine: "an OpenAI-compatible speech endpoint" |
| [Kyutai Pocket TTS](https://huggingface.co/kyutai/pocket-tts) | CC-BY-4.0 | Y | en, fr, de, pt, it, es | **CPU** | – | (unverified) | – | LocalAI |
| [NeuTTS Air](https://huggingface.co/neuphonic/neutts-air) | Apache-2.0 | Y | en | **CPU** / on-device | – | Yes | – | LocalAI |
| [OuteTTS-1.0-0.6B](https://huggingface.co/OuteAI/OuteTTS-1.0-0.6B) | Apache-2.0 (the 1B is NC-SA) | Y | ~11 incl. lv | CPU (llama.cpp) | – | Yes | – | LocalAI |
| [Orpheus 3B](https://huggingface.co/canopylabs/orpheus-3b-0.1-ft) | Apache-2.0. Llama 3.2 terms may also bind (unverified) | Y/C | en (+ research releases) | GPU | – | Yes | – | [Orpheus-FastAPI](https://github.com/Lex-au/Orpheus-FastAPI) (stale since 2025-07) |
| [Kani-TTS-2](https://huggingface.co/nineninesix/kani-tts-2-pt) | LFM 1.0: commercial until US$10M revenue | C | en, es, **ky** | GPU, 3 GB | RTF ~0.2 | Yes | – | none (dev) |
| [KittenTTS 2](https://huggingface.co/KittenML/kitten-tts-2) | Community licence: commercial until US$1M revenue or funding | C | 16 (list not extracted) | **CPU**, ternary | – | – | – | LocalAI (v2 unverified) |
| [IndexTTS-2](https://huggingface.co/IndexTeam/IndexTTS-2) | bilibili licence: ceiling at 100M MAU / RMB 1bn | C | en, zh | GPU | – | Yes, emotion control | – | vLLM-Omni (supported-models list) |
| [Higgs Audio v2](https://huggingface.co/bosonai/higgs-tts-2-3b-base) | Boson licence: ceiling at 100k annual active users | C | 3 | GPU | – | Yes | – | vLLM-Omni |
| [Fish Audio Drama 3](https://huggingface.co/fishaudio/drama-3) | Fish Community Licence: commercial under US$500k revenue, **no hosted service**. HF metadata says a research licence, which conflicts | C | 31 (lacks ky, uz, yue, ha) | Datacentre GPU, 35B MoE | <100 ms first audio on H200 | Yes | **1281 (#1 open)** | SGLang-Omni. Not servable on vLLM 0.34.0 per one note; listed as served on the vLLM-Omni speech page per another (conflicting) |
| [Fish S2 Pro](https://huggingface.co/fishaudio/s2-pro) | Research licence; commercial needs a separate licence | N | 31 | GPU (4B) | TTFA ~100 ms on H200 | Yes | 1107 | vLLM-Omni |
| [OmniVoice](https://huggingface.co/k2-fsa/OmniVoice) | **CC-BY-NC** (Emilia data); code Apache-2.0 | N | **35/35**, incl. yue, ha, yo, si, ky, uz, kk and arz/afb/acm/ary/arb | GPU; CPU port | RTF 0.025 | Yes | – | vLLM-Omni, LocalAI |
| [Higgs TTS 3](https://huggingface.co/bosonai/higgs-tts-3-4b) | Research and non-commercial (creator-content exception) | N | 31 | GPU | – | Yes | 1034 | vLLM-Omni |
| [Breeze-TTS-2](https://huggingface.co/BreezeBlue/Breeze-TTS-2) | NC, outputs included | N | en, zh | GPU | – | – | 1229 | vLLM-Omni |
| [Voxtral-4B-TTS](https://huggingface.co/mistralai/Voxtral-4B-TTS-2603) | CC-BY-NC-4.0 | N | 9 | GPU | – | – | 1094 | vLLM-Omni |
| [XTTS-v2](https://huggingface.co/coqui/XTTS-v2/blob/main/LICENSE.txt) | CPML: "only non-commercial use … and its outputs"; licensor defunct | N | 14 | GPU | – | 6 s clip | 917 | LocalAI |
| F5-TTS, Spark-TTS, Llasa, Fish 1.5/S1-mini, MaskGCT (unverified), Phonon, Reverb-TTS | CC-BY-NC(-SA) | N | mostly en/zh | GPU | – | Yes | – | mixed |
| [Meta MMS-TTS](https://huggingface.co/facebook/mms-tts-swh) | CC-BY-NC 4.0 on every card checked, derivatives included | N | nearly all | CPU (VITS) | – | No | – | none |

The pattern repeats: **MIT or Apache code paired with non-commercial weights**. F5/E2, OmniVoice, MaskGCT and Llasa inherit it from the Emilia training set ([F5-TTS README](https://github.com/SWivid/F5-TTS), [OmniVoice card](https://huggingface.co/k2-fsa/OmniVoice)). Community fine-tunes labelled Apache or MIT on top of OmniVoice, MMS, F5 or XTTS bases conflict with their lineage. VoiceTut-TTS (Egyptian Arabic) on OmniVoice is one example ([HF](https://huggingface.co/mohammedaly22/VoiceTut-TTS)). Treat such labels as **N** until the authors explain them. The best-ranked open voices on the arena are non-commercial or capped, apart from Ming-3.0-tts. VibeVoice is MIT, but its card says "limited to research purposes" ([card](https://huggingface.co/microsoft/VibeVoice-Realtime-0.5B)).

**Per-language small models with commercial labels.** These fill long-tail rows in §4. Piper voices: lv aivars, bg dimitar, ro mihai, uk lada / ukrainian_tts, kk issai, bn / ta / si "google" (CC-BY-SA), ar_JO clartts, ur fasih / aegis ([voices.json](https://huggingface.co/rhasspy/piper-voices/blob/main/voices.json)). Coqui VITS (BSD-3) for bg, lt, lv and ro, packaged in sherpa-onnx ([.models.json](https://raw.githubusercontent.com/idiap/coqui-ai-TTS/dev/TTS/.models.json), [sherpa release](https://github.com/k2-fsa/sherpa-onnx/releases/tag/tts-models)). [BgTTS-40M](https://huggingface.co/beleata74/BgTTS-40M-Engram-Loop) (Apache, CPU). [tiny-voca-arabic](https://huggingface.co/oddadmix/tiny-voca-arabic) (Apache, CPU, MSA). [Mithi-v2-flash](https://huggingface.co/Oomni/mithi-v2-flash) (Apache, Indic). [Kokoro Kazakh](https://huggingface.co/TilLabs/kokoro-tts-kazakh) (Apache). [Anadil Uzbek](https://huggingface.co/Anadilorg/Anadil_Uzbek_TTS) (MIT VoxCPM2 adapter on Common Voice CC0). [hk-cantonese Qwen3-TTS](https://huggingface.co/jmtl/hk-cantonese-cc0-qwen3-tts) (Apache; the base data is undisclosed). Open Bible VITS for [ha](https://huggingface.co/multilingual-tts/VITS-OpenBible-Hausa), [sw](https://huggingface.co/multilingual-tts/VITS-OpenBible-Swahili) and [yo](https://huggingface.co/Phoonnx/vits-yo-openbible-graphemes) (CC-BY-SA, Bible domain).

Two notes conflict on Piper's lv and lt voices. Their model cards give CC0 (lv aivars) and CC-BY-4.0 (lt reginute1) data. Piper's own commercial list leaves aivars off because its base is undocumented, and leaves reginute1 off because its chain runs through irina and lessac. This map follows Piper's list and marks both **conditional**.

---

## 3. Cloud providers: four shut down in a year, and OpenAI's speech models end next

Price is list price per 1M characters, USD, pay-as-you-go. "Auto/tel" records whether the provider's terms say anything specific about automated or telephony use; judging that is left to the consumer.

| Provider / model | Reach | Probe coverage (long tail) | Price per 1M chars | TTFA (published) | Cloning, and its terms | Auto/tel clause | Status |
|---|---|---|---|---|---|---|---|
| **Azure AI Speech** | config: LiteLLM `azure/speech/…` ([doc](https://docs.litellm.ai/docs/providers/azure_ai_speech)) | ~35/38. Has ur, lv, lt, bg, uz, kk, bn, fil, si, sw, ms, yue, ar-EG/SA/AE/IQ/MA, en-IE/NG/KE/SG/IN, de-CH. **No ky, ha, yo**. Many long-tail locales have only 2 standard voices ([languages](https://learn.microsoft.com/en-us/azure/ai-services/speech-service/language-support?tabs=tts)) | Neural $15, HD $22, custom $24–48 ([Retail API](https://prices.azure.com/api/retail/prices)) | none | Personal / custom voice; own voice, in-app recording ([CoC](https://learn.microsoft.com/en-us/legal/ai-code-of-conduct)) | **Yes**: disclosure required; deceptive "unsolicited phone calls" banned | live |
| **Google Cloud TTS, Chirp 3 HD** | config: LiteLLM `vertex_ai/chirp` ([doc](https://docs.litellm.ai/docs/providers/vertex_speech)) | Has ur-IN, lv, lt, bg, bn-IN, sw-KE, uk, ta, yue-HK (Preview), ar-XA only. Lacks ky, uz, kk, fil (legacy voices have it), ms, si, ha, yo and en-NG/KE/SG/IE ([Chirp 3 HD](https://docs.cloud.google.com/text-to-speech/docs/chirp3-hd)) | Standard $4, Neural2 $16, **Chirp 3 HD $30**, custom voice $60 ([pricing](https://cloud.google.com/text-to-speech/pricing)) | none ("low latency") | Instant custom voice, allowlisted | No call clause; impersonation and spam banned ([policy](https://policies.google.com/terms/generative-ai/use-policy)) | live. Streams MULAW/ALAW |
| **Gemini 3.8 Flash / Flash-Lite TTS** | config: LiteLLM `gemini/`, `vertex_ai/gemini-*-tts`. No streaming, pcm16 only via LiteLLM. Whether 3.8 model IDs route was not confirmed | 100+/130+ languages. Has lv, lt*, bg, ky, uz, kk, bn, si, sw*, **ha**, fil, yue, MSA, Egyptian (*Flash-only). **No ur, uk, yo** (verified above) ([page](https://aistudio.google.com/docs/speech-generation)) | Per token: Flash $0.50 in / $9 out per 1M tokens to 2026-12-31, then $1 / $18. At 25 tokens/s that is ≈$0.0135/min ([pricing](https://aistudio.google.com/docs/pricing)) | none | Voice replication needs consent audio | No call clause | live |
| **Amazon Polly** | config: LiteLLM `aws_polly/` ([doc](https://docs.litellm.ai/docs/providers/aws_polly)) | ~21. Has en-IE, en-SG, de-CH, yue, ar-AE, MSA (standard). **No** ur, lv, lt, uk, sw, bg, ky, bn, fil, uz, ms, kk, ta, si, ha, yo. ru and ro are standard only ([voices](https://docs.aws.amazon.com/polly/latest/dg/available-voices.html)) | Standard $4, Neural $16, Generative $30, Long-form $100 ([pricing](https://aws.amazon.com/polly/pricing/)) | none | Cloning under biometric consent terms ([§50.18](https://aws.amazon.com/service-terms/)) | No call clause; spam banned ([AUP](https://aws.amazon.com/aup/)) | live |
| **Alibaba Model Studio** (qwen3-tts-flash, CosyVoice v3, qwen-audio-3.x) | **(dev?)**. LiteLLM docs list no DashScope TTS ([doc](https://docs.litellm.ai/docs/text_to_speech)), but LiteLLM `main` (2026-12-06) has `dashscope` TTS code and a `speech()` branch ([main.py](https://github.com/BerriAI/litellm/blob/main/litellm/main.py)). Needs a test | ~10 large languages + **Cantonese** and other Chinese dialects ([voices](https://www.alibabacloud.com/help/en/model-studio/qwen-tts-voice-list)) | $10–30. Chinese characters count double ([pricing](https://www.alibabacloud.com/help/en/model-studio/model-pricing)) | none | Own voice only (trial terms, seen via snippet) | not found | live. CosyVoice region availability conflicts between pages |
| **OpenAI** tts-1 / -hd / gpt-4o-mini-tts | config (native) | Has ur, lv, lt, bg, kk, sw, tl, ms, ta, uk. No bn, ky, uz, si, ha, yo, yue; "optimised for English" ([guide](https://developers.openai.com/api/docs/guides/text-to-speech)) | $15 / $30; mini-tts $12 per 1M audio tokens ([pricing](https://developers.openai.com/api/docs/pricing)) | none | Custom voices approved by OpenAI, with consent recording | Disclosure required; impersonation and spam banned ([policies](https://openai.com/policies/usage-policies/)) | **Shuts down 2027-01-06** (verified) |
| **ElevenLabs** v3 / Multilingual v2 / Flash v2.5 | config: LiteLLM ([doc](https://docs.litellm.ai/docs/providers/elevenlabs.md)) | **v3: everything except si**, incl. ky, uz, kk, ha, **yo**, yue. Arabic only as "ar" ([models](https://elevenlabs.io/docs/overview/models)) | v3 / v2 **$80**, Flash $40 ([pricing](https://elevenlabs.io/pricing/api)) | Flash ~100 ms (model only) | Consent required. Which plan grants commercial use is not stated on the pricing page | **Yes**: unlawful automated calling and calls without consent banned; AI disclosure required ([policy](https://elevenlabs.io/use-policy)) | live |
| **MiniMax** speech-2.6 / 2.8 | config: LiteLLM `minimax/speech-2.6-*`; 2.8 unconfirmed ([doc](https://docs.litellm.ai/docs/providers/minimax)) | ~40 incl. bg, fil, yue, ms, ta, uk, ro; no ur, bn, lv, lt, kk, uz, ky, sw, ha, yo ([API](https://platform.minimax.io/docs/api-reference/speech-t2a-intro)) | $60–100 ([pricing](https://platform.minimax.io/docs/guides/pricing)) | none | $1.50 per clone | ToS unreadable (503) | live |
| **Mistral** Voxtral Mini TTS 3 | config: LiteLLM `mistral/` ([doc](https://docs.litellm.ai/docs/providers/mistral)) | "35+ languages", no list ([card](https://docs.mistral.ai/models/voxtral-mini-tts-3-0)) | $13 | ~100 ms (on the deprecated 26-03 model) | Yes | not checked | preview. **Voxtral TTS 26-03 deprecated 2026-10-31** |
| **Gradium** | config: LiteLLM v1.112.0+ ([doc](https://docs.litellm.ai/docs/providers/gradium)) | no list | – | – | – | – | live |
| **AssemblyAI-TTS-1** | config: OpenAI-compatible endpoint ([doc](https://www.assemblyai.com/docs/tts/openai-compatibility)) | en, es, de, it, pt, fr | – | – | Consent; expires after 60 days | – | live |
| **Groq** (Orpheus en, Arabic-Saudi) | config: OpenAI-shaped endpoint ([doc](https://console.groq.com/docs/text-to-speech)) | en; Saudi Arabic | $22 / $40 | – | – | – | **Preview, "should not be used in production"** ([models](https://console.groq.com/docs/models)) |
| **Inworld TTS-2 / Flash** | **dev**: the OpenAI-compatible base covers chat only; TTS is native `/tts/v1/voice` ([guide](https://inworld.ai/resources/tts-openai-sdk-drop-in-replacement)) | **Everything except ha and yo**, incl. separate codes for arz, afb, ary and an ar-IQ locale, in tiers T1–T3 ([multilingual](https://docs.inworld.ai/tts/capabilities/multilingual)) | $25 / Flash $15, down to $12.50 / $7 ([pricing](https://inworld.ai/pricing)) | **P90 100 ms / 20 ms** server-side ([models](https://docs.inworld.ai/docs/tts/tts-models)) | 2 clones on demand | Disclosure required; no call clause ([AUP](https://inworld.ai/aup)) | live |
| **Cartesia** Sonic 3.6 | dev | 44 incl. ur, bg, bn, tl, ms, ta, uk ([models](https://docs.cartesia.ai/build-with-cartesia/tts-models)) | ~$38–65. **Free plan non-commercial** ([pricing](https://cartesia.ai/pricing)) | none | Explicit consent | **Yes**: call law, consent, opt-outs and suppression lists are on the customer ([AUP](https://cartesia.ai/legal/acceptable-use)) | live |
| **Deepgram** Aura-2 | dev | en-US/GB/AU/PH, es-ES/MX/CO/AR/419, nl, fr, de, it, ja ([models](https://developers.deepgram.com/docs/tts-models)) | $30 | none | – | unverified (AUP 404) | live |
| **Fish Audio** API (S3 Pro, S2.1) | dev | 68 / 83 languages; no list. Trade press says S2.1 has sw, ha, yo **(unverified)** ([models](https://docs.fish.audio/developer-guide/models-pricing/models-overview)) | $15 per 1M **UTF-8 bytes** ([pricing](https://docs.fish.audio/developer-guide/models-pricing/pricing-and-rate-limits)) | – | – | Unsolicited mass content banned; commercial use for paid users only ([ToS](https://fish.audio/terms-of-service/)) | live. s1 retires 2026-12-31 |
| Rime (Coda, Mist v3) | dev | Coda 10 incl. ar, hi ([models](https://docs.rime.ai/api-reference/models)) | ≈$24–30 | Mist v3 ~37 ms P50 (vendor) | Enterprise only | – | live. Mist v2 retired 2026-12-03 |
| Murf Falcon 2.1 | dev | "35 languages" | ~$10 | <100 ms | – | – | live |
| Speechmatics | dev | English only | $11 | – | – | – | live |
| Sarvam Bulbul v3 / v4-flash | dev | bn-IN, en-IN, hi, ta + 7 Indic; no ur, si ([API](https://docs.sarvam.ai/api-reference-docs/text-to-speech/convert)) | ≈₹2,000 | – | ₹20 per 10k chars | – | live |
| Yandex SpeechKit | dev | ru, kk, uz, de, en, he ([voices](https://aistudio.yandex.ru/docs/en/speechkit/tts/voices)) | $11 (v1); ≈$5.3 (v3, full 250-character requests) | – | Brand Voice | – | live |
| Spitch | dev | **yo, ha**, ig, am, en ([LiveKit plugin](https://cdn.jsdelivr.net/gh/livekit/agents@main/livekit-plugins/livekit-plugins-spitch/README.md)) | not found | – | – | – | live |
| **Hume Octave** | – | – | – | – | – | – | **Shut down 2026-11-13** ([archived changelog](https://web.archive.org/web/20261003165626/https://dev.hume.ai/changelog)) |
| **PlayHT** | – | – | – | – | – | – | **Shut down** after Meta acquired it; shown as gone by 2026-01-06 ([archive](https://web.archive.org/web/20260106201747/https://play.ht/)) |
| **LMNT** | – | – | – | – | – | – | **Shut down**, no date given ([lmnt.com](https://lmnt.com)) |
| **Sber SaluteSpeech** | – | – | – | – | – | – | **API closed after 2026-11-30**; models moved to cloud.ru ([changelog](https://developers.sber.ru/docs/ru/salutespeech/changelog/latest)) |
| Resemble TTS | – | – | – | – | – | – | Reportedly no new TTS customers **(unverified)** ([review](https://www.voiceflow.com/articles/resemble-ai)) |

No provider's terms ban automated or telephony TTS outright. ElevenLabs, Cartesia and Microsoft are the only ones whose text names calls.

### 3a. Automated outbound calls: Azure, Google, ElevenLabs in detail

The three widest config-only clouds, read closer on 2026-12-06: what their terms say about synthetic speech in automated outbound calls. Quotes and links only; judging them is the consumer's. None names the TCPA or another robocall law in the contract itself.

| | Microsoft Azure AI Speech | Google Cloud TTS / Gemini API TTS | ElevenLabs |
|---|---|---|---|
| Automated calls | Not banned. "To make unsolicited phone calls, bulk communications, posts, or messages" is listed as inappropriate use; deceptive or unlawful use is banned; IVR and call centres are an approved use case for custom neural voice | Not addressed by name. The general AUP bans spam, unsolicited solicitations, unlawful and fraudulent use; the Service Specific Terms have no TTS section | **Allowed, with conditions** (ElevenAgents Terms §3.6): every consent and disclosure telecom law requires before the call, business name and purpose stated at the start, opt-outs recognised and recorded. Unlawful or non-consented automated calling is banned. The inbound "Reception" product may not be used for telemarketing; political campaigning needs written consent |
| AI disclosure | **Required**: the synthetic nature of the voice must be disclosed (Code of Conduct, Transparency Note); how much depends on context, a spoken introduction suggested for voice-only use | No affirmative rule; banned is impersonation "without explicit disclosure, in order to deceive" and passing output off as human-made to deceive | **Required** for Agents (§3.5): each user told before use that they talk to AI, and whether it is recorded |
| Consent | Notices and consents "as required by applicable law" | Not addressed for callees; from 2027-01-05 no use of personal data or biometrics without legally required consent | All consents the law requires; records kept for the longer of the legal period or five years. A docs page (not legal advice) treats its voices as "artificial or prerecorded voices" under the TCPA |
| Cloning / voice choice | Custom neural voice and personal voice are Limited Access: Microsoft-managed customers, approved use cases, talent's written and recorded consent; personal voice is not approved for telephony; never politicians or officials | Instant Custom Voice allow-listed through sales; the voice owner records a fixed consent statement | No clone of a living person without explicit, informed consent |
| Commercial use | Prebuilt-voice output commercial on the **paid tier only** (free F0 not granted) | No plan limit on Cloud. Gemini API: business use only, paid tier for apps serving the EEA, Switzerland or UK, nothing aimed at under-18s | **Free plan non-commercial**; Starter and up commercial |
| Sources | [Code of Conduct v4.0](https://learn.microsoft.com/en-us/legal/ai-code-of-conduct) (2026-05-01); [Product Terms](https://www.microsoft.com/licensing/terms/productoffering/MicrosoftAzure/EAEAS) (undated); [Transparency Note](https://learn.microsoft.com/en-us/azure/foundry/responsible-ai/speech-service/text-to-speech/transparency-note); [Disclosure for voice talent](https://learn.microsoft.com/en-us/azure/foundry/responsible-ai/speech-service/text-to-speech/disclosure-voice-talent) (2026-03-31); [Disclosure guidelines](https://learn.microsoft.com/en-us/legal/cognitive-services/speech-service/text-to-speech/concepts-disclosure-guidelines); [Limited Access](https://learn.microsoft.com/en-us/legal/cognitive-services/speech-service/custom-neural-voice/limited-access-custom-neural-voice) | [Service Specific Terms](https://cloud.google.com/terms/service-terms) (2026-04-02); [AUP](https://cloud.google.com/terms/aup) (2026-10-12); [GenAI Prohibited Use Policy](https://policies.google.com/terms/generative-ai/use-policy) and its [2027-01-05 update](https://policies.google.com/terms/generative-ai/use-policy/update); [Gemini API terms](https://aistudio.google.com/docs/terms) (2026-03-23); [Instant Custom Voice](https://docs.cloud.google.com/text-to-speech/docs/chirp3-instant-custom-voice) | [Terms](https://elevenlabs.io/terms-of-use), [Prohibited Use Policy](https://elevenlabs.io/use-policy), [ElevenAgents Terms](https://elevenlabs.io/agents-terms), [Reception Terms](https://elevenlabs.io/reception-by-elevenagents-terms) (all 2026-10-09); [Disclosure requirement](https://elevenlabs.io/docs/eleven-agents/legal/disclosure-requirement); [TCPA guide](https://elevenlabs.io/docs/agents-platform/legal/tcpa); [pricing](https://elevenlabs.io/pricing) |

Not read: ElevenLabs' EU Voice Library Addendum. The Microsoft Product Terms page shows no version date.

---

## 4. Language × option matrix: commercial-OK options per probe language

**Self-hosted** lists open options whose weights allow commercial use, with conditions in brackets; **bold** marks an engine units already carries (in a commercially usable form). **Cloud config** = config-only through LiteLLM or an OpenAI-shaped endpoint. **Cloud dev** = needs an adapter. Abbreviations: Az Azure, GC Google Chirp 3 HD, GCl Google legacy voices, GG Gemini 3.8 Flash TTS (Gemini API), Po Polly, EL ElevenLabs v3, OA OpenAI (gone 2027-01-06), MM MiniMax, In Inworld, Ca Cartesia, Ali Alibaba. Sources are in §1–§3 and the long-tail notes behind them.

| Language | Self-hosted, commercial-OK | Cloud config | Cloud dev | Gap / caveat |
|---|---|---|---|---|
| Urdu ur | ZONOS3-Mini; Indic Parler (GPU); Piper fasih/aegis (MIT label, off Piper's list, conditional) | Az (ur-PK/IN, 2 voices), GC (ur-IN), EL, OA | In, Ca | **GG lacks ur.** No arena evidence |
| Latvian lv | Coqui lv VITS (BSD-3); Supertonic 3 (RAIL); Piper aivars (conditional); OuteTTS-0.6B | Az, GC, GG, EL, OA | In | No GPU-class multilingual model declares lv |
| Spanish es / es-419 | **VoxCPM2**; Kokoro, Chatterbox, Qwen3, CosyVoice3, ZONOS3, Supertonic, Piper davefx/sharvard | Az (22 es-* locales), GC (es-US), GG, Po (es-MX/US), EL, OA, MM | Deepgram (es-419/MX/CO/AR), Ca, In | No clean Piper LatAm voice; LatAm accent self-hosted only via a cloning reference |
| English US / UK | **VoxCPM2**; Kokoro, Chatterbox, Piper joe/mike/alba/vctk… | all | all | units' Piper `lessac` and Silero `en_0` are **NC** |
| English AU / IN | VoxCPM2 / zero-shot via a reference clip | Az, GC, Po, EL (accents) | Sarvam (en-IN), Deepgram (AU) | No open model declares these locales |
| English IE / SG | same | Az (2 voices each), Po (Niamh, Jasmine) | Deepgram Aura-1 (IE) | |
| English NG / KE | same | **Az only** (2 standard voices each) | – | Thinnest English locales |
| Swedish sv | **VoxCPM2**; Chatterbox, Supertonic, ZONOS3, Piper nst | Az, GC, GG (Flash), Po, EL, OA, MM | Ca, In | |
| Ukrainian uk | Piper lada/ukrainian_tts, Coqui uk, Supertonic 3, ZONOS3; Silero `v5_cis_base` (MIT, not deployed) | Az, GC, Google Cloud Gemini 2.5 (uk-UA), EL, OA, MM | In, Ca | **GG 3.8 lacks uk**; VoxCPM2 unofficial (WER 6.3) |
| Swahili sw | **VoxCPM2**; Chatterbox; OpenBible VITS (CC-BY-SA, Bible domain) | Az (sw-KE/TZ), GC (sw-KE), GG (Flash), EL, OA | In | Piper lanfrica is non-profit only |
| Bulgarian bg | Piper dimitar, Coqui bg, BgTTS-40M, Supertonic 3, ZONOS3 | Az, GC, GG, EL, OA, MM | In, Ca | Silero bg is NC |
| Danish da | **VoxCPM2**; Chatterbox, Supertonic 3, ZONOS3 | Az, GC, Po, EL, MM | Ca, In | Piper talesyntese is NC (lessac) |
| Kyrgyz ky | Silero `v5_cis_base` (MIT, stress marks); Kani-TTS-2 (LFM, under US$10M) | GG, EL | In (T3) | **No Az / Google Cloud / Polly**; open side licence-thin |
| Bengali bn | Indic Parler, maya2-native (OpenAI endpoint), Mithi, Coqui bn, ZONOS3, Piper bn_BD (CC-BY-SA) | Az, GC (bn-IN), GG (Bangla), EL | Sarvam, In, Ca | bn-BD vs bn-IN differ by provider |
| Tagalog / Filipino tl/fil | **VoxCPM2**; ZONOS3 | Az (incl. HD), GCl (Neural2), GG, EL, OA, MM | Ca, In | Piper Filipino community voice is NC-SA |
| Uzbek uz | Silero `v5_cis_base` (MIT); Anadil VoxCPM2 adapter (MIT) | Az (2 voices), GG, EL | In, Yandex | Community only, self-hosted |
| German de / de-CH | **VoxCPM2**; most models | Az, GC, GG, Po, EL, OA, MM | all | **de-CH: Az (2 voices) and Po (Sabrina) only**; no open model |
| French fr | **VoxCPM2**; most models | all | all | |
| Italian it | **VoxCPM2**; most models | all | all | |
| Polish pl | **VoxCPM2**; Chatterbox, Supertonic, Piper darkman/gosia… | Az, GC, GG, Po, EL, OA, MM | In, Ca | |
| Norwegian no/nb | **VoxCPM2**; Chatterbox, ZONOS3, Piper talesyntese/nvcc | Az, GC, Po, EL, MM | Ca, In | |
| Arabic MSA | **VoxCPM2** (WER 13); Chatterbox, Magpie, Supertonic, tiny-voca, Piper clartts | Az (ar-SA etc.), GC (ar-XA), GG, Po (arb), EL, OA, MM | In, Ca, Rime | |
| Arabic Egyptian | none clean (OmniVoice and its fine-tunes are NC) | Az (ar-EG), GG (Egyptian), Google Cloud Gemini (ar-EG) | In (arz) | **Self-hosted gap** |
| Arabic Gulf | none (OmniVoice NC) | Az (ar-AE/SA/KW/QA/BH), Po (ar-AE), EL v2 (ar-AE), Groq Saudi (preview) | In (afb) | **Self-hosted gap** |
| Arabic Iraqi | none (OmniVoice NC) | Az (ar-IQ, 2 voices) | In (ar-IQ locale only) | **Self-hosted gap**; no dialect code anywhere |
| Arabic Moroccan | piper-darija / DarijaTTS (lineage unverified) | Az (ar-MA) | In (ary, T3) | Effectively a self-hosted gap |
| Malay ms | **VoxCPM2**; Chatterbox, ZONOS3 | Az (incl. HD), EL, OA, MM | Ca | GPU only, self-hosted |
| Mandarin zh | **VoxCPM2**; Qwen3, CosyVoice3, Kokoro, Piper chaowen… | all | Ali, all | |
| Cantonese yue | **VoxCPM2** (WER 38.6); CosyVoice3; hk-cantonese Qwen3 adapter | Az (zh-HK, yue-CN), GC (yue-HK Preview), Po, GG, EL, MM | In, Ali | Open quality is weak per vendor data |
| Japanese ja | **VoxCPM2**; Kokoro, Qwen3, CosyVoice3, Chatterbox | Az, GC, GG, Po, EL, OA, MM | all | Piper ja is NC |
| Turkish tr | **VoxCPM2**; Chatterbox, Supertonic, ZONOS3 | Az (incl. HD), GC, GG, Po, EL, OA, MM | In, Ca | Piper tr is NC |
| Russian ru | **Piper denis/dmitri**, **VoxCPM2**; Silero `v5_cis_base` (MIT); Qwen3, CosyVoice3, Chatterbox | Az, GC, GG, Po (standard), EL, OA, MM | Yandex, In | units' Silero `v4_ru` and Piper irina/ruslan are **NC** |
| Kazakh kk | Piper issai/iseke/raya (CC-BY), Silero `v5_cis_base`, Kokoro Kazakh | Az, GG, EL, OA | In, Yandex | |
| Romanian ro | Piper mihai, Coqui ro, Supertonic 3, ZONOS3 | Az (incl. HD), GC, GG, Po (standard), EL, MM | In, Ca | VoxCPM2 unofficial (WER 21.6) |
| Dutch nl | **VoxCPM2**; Chatterbox, Supertonic, Piper (several) | all | all | |
| Portuguese pt-BR | **VoxCPM2** (BR/PT not distinguished); Kokoro, Qwen3, Piper cadu/jeff/faber | Az, GC, GG, Po, EL, OA | all | |
| Hindi hi | **VoxCPM2** (WER 19.7); Indic Parler, maya2, Mithi, Chatterbox(-hi), Magpie, Supertonic | Az (incl. MAI), GC, GG, Po, EL, OA, MM | Sarvam, In | Piper hi voices are NC or IITM-restricted |
| Tamil ta | Indic Parler, maya2, Mithi, ZONOS3, Piper ta_IN (CC-BY-SA) | Az, GC, GG, EL, OA, MM | Sarvam, Ca, In | |
| Sinhala si | Piper si_LK google (CC-BY-SA), chan4lk Piper (MIT) | Az (si-LK, 2 voices), GG | In (T2) | **EL lacks si**; Piper only, self-hosted |
| Lithuanian lt | Coqui lt VITS (BSD-3), Supertonic 3; Piper reginute1 (conditional), ingute (RAIL-D) | Az, GC, GG (Flash), EL, OA | In | |
| Hausa ha | OpenBible VITS (CC-BY-SA, Bible domain) only | GG (Flash and Lite), EL | Spitch, Intron | **Gap**: no Az / Google Cloud / Polly / Inworld; weak open option |
| Yoruba yo | OpenBible VITS (CC-BY-SA, Bible domain) only | **EL only** | Spitch | **Largest gap**: one config-only cloud, no general-domain open model |

**Wide-coverage notes beyond the set.** OmniVoice declares 646 languages (NC). Inworld claims 470 across three tiers, of which tier 3 is "not evaluated". Gemini 3.8 Flash TTS lists 130+, ElevenLabs v3 70+, Fish S2 / Drama 3 80+ (restricted), and Higgs TTS 3 100+ (NC).

---

## 5. Reach: config for most clouds and strong open models, dev for the rest

**LiteLLM.** The docs list 9 TTS providers ([docs](https://docs.litellm.ai/docs/text_to_speech)). The code on `main` (2026-12-06, latest release v1.112.2) has TTS transformations for aws_polly, azure, dashscope, edenai, elevenlabs, gnani, gradium, minimax, mistral, replicate, runwayml, vertex_ai and gemini, plus `openai`. Any `openai_compatible_providers` entry (hosted_vllm, groq, deepinfra, together_ai, xinference, …), or `openai/<model>` with an `api_base`, goes down the plain OpenAI `/audio/speech` path ([main.py](https://github.com/BerriAI/litellm/blob/main/litellm/main.py), [constants.py](https://github.com/BerriAI/litellm/blob/main/litellm/constants.py)). So **any self-hosted server speaking `/v1/audio/speech` is config**: `model: openai/<served-name>`, `api_base: …/v1`, and a dummy key. That is inferred from the code path; the docs do not show a TTS `api_base` example. Documented LiteLLM limits: Gemini TTS has no streaming and pcm16 only. Streaming for Azure and Polly is undocumented.

| Server (OpenAI `/v1/audio/speech`) | Licence / activity | Runs on | TTS models it puts behind the endpoint |
|---|---|---|---|
| [vLLM-Omni](https://docs.vllm.ai/projects/vllm-omni/en/latest/serving/speech_api/) | Apache-2.0, pushed 2026-12-06 | GPU, one model per server | Speech-API page: Qwen3-TTS, Fish S2 Pro / Drama 3, Voxtral TTS, CosyVoice3, Gepard, OmniVoice, VoxCPM2, MOSS-TTS-Nano, Breeze-TTS-2, Chatterbox. [Supported-models list](https://docs.vllm.ai/projects/vllm-omni/en/latest/models/supported_models/) adds Higgs v2/v3, VibeVoice, IndexTTS-2, GLM-TTS, Ming, Confucius4, AuK (endpoint coverage for these is unconfirmed). Custom-voice upload needs a consent ID |
| [LocalAI](https://localai.io/docs/models/capabilities/audio/text-to-audio/) | MIT, pushed 2026-12-06 | CPU and CUDA builds | piper, coqui/XTTS, kokoro, chatterbox, qwen-tts / qwen3-tts-cpp, vibevoice, neutts, voxcpm, fish-speech, omnivoice-cpp, pocket-tts, supertonic, magpie, moss-tts, kitten-tts, outetts, sherpa-onnx. Some examples use `/tts`, and some backends ignore `speed` / `instructions` |
| [Kokoro-FastAPI](https://github.com/remsky/Kokoro-FastAPI) | Apache-2.0, pushed 2026-12-01 | CPU / GPU | Kokoro |
| [Speaches](https://speaches.ai/usage/text-to-speech/) | MIT | CPU (ONNX) | Kokoro documented; Piper claimed in the README |
| [Chatterbox-TTS-Server](https://github.com/devnen/Chatterbox-TTS-Server) | MIT, pushed 2026-05 | GPU / CPU | Chatterbox Original, Multilingual, Turbo |
| ZONOS3-Mini servers | MIT / Apache | CPU (ggml) / GPU | ZONOS3-Mini |
| maya2-native engine | Apache-2.0 | GPU | maya2 (Indic) |
| Orpheus-FastAPI | Apache-2.0, stale since 2025-07 | GPU via llama.cpp | Orpheus |
| openedai-speech / chatterbox-tts-api / AllTalk | **AGPL-3.0**; openedai **archived** | – | XTTS, Piper, Chatterbox |

**Needs development** (no LiteLLM route and no OpenAI-shaped endpoint found):

| Side | Options |
|---|---|
| Cloud | Inworld, Cartesia, Deepgram, Fish Audio API, Rime, Murf, Speechmatics, Sarvam, Yandex, Narakeet, Spitch. Alibaba is unclear (code yes, docs no) |
| Self-hosted | **Silero** (no OpenAI server found); sherpa-onnx-native models outside LocalAI (Coqui / Piper / MMS VITS, Matcha, ZipVoice); Indic Parler-TTS, IndexTTS-2 (outside vLLM-Omni), F5-TTS, Kyutai TTS, Dia, CSM, MeloTTS, Kani-TTS |

---

## 6. Quality evidence is English-first, and silent on the long tail

| Board | Method | Top (2026-12-06) | Open models | Limits |
|---|---|---|---|---|
| [Artificial Analysis Speech Arena](https://artificialanalysis.ai/text-to-speech/leaderboard) | Elo, 108 models, 20 open | Qwen-Audio-3.1-TTS-Plus 1353, Eleven v4 Turbo 1346, Fish S3 Pro 1340, Eleven v4 1339, StepAudio 3 1310, Speechify Simba 3.5 1298, Cartesia Sonic 3.6 1297, **Gemini 3.8 Flash TTS 1286**, Fish Drama 3 1281, Inworld Realtime TTS-2 1275 | [Open view](https://artificialanalysis.ai/text-to-speech/leaderboard/open-weights): Drama 3 1281, Breeze 2 1229, Ming-3.0 1180, S2 Pro 1107, Voxtral 1094, Magpie 1064, Kokoro 1060, Chatterbox 1022 | English board; accent filter US/UK only. Qwen3-TTS (open), VoxCPM2, ZONOS3, CosyVoice and OmniVoice are not rated |
| AA Multilingual Arena (since 2026-09-22) | 9 languages: ja, zh, hi, es, de, fr, pt, vi, ar ([post](https://x.com/ArtificialAnlys/status/2102490340678856997)) | Reportedly Cartesia leads 8 of 9 and Inworld leads Mandarin **(unverified, search summary only)** | – | Board page not reachable for us |
| [TTS Arena V2](https://tts-agi-tts-arena-v2.hf.space/api/leaderboard?type=tts) | Bradley–Terry, conservative lower bound | Aurora (stealth) 1694, Gradium 1616, MiniMax Speech 02 HD 1584, Inworld TTS 1.5 MAX 1580 | Kokoro v1.0 #28; Chatterbox #25; CosyVoice 2 #40 | English main board, older entries; the `open` flag is unreliable |
| [Open TTS Leaderboard](https://github.com/huggingface/open-tts-leaderboard) | Open models only: WER/CER (Qwen3-ASR), SIM, RTFx on H200, TTFA p50/p95 on A100 and CPU, UTMOS (English) | Multilingual leaders reportedly OmniVoice, S2 Pro, CosyVoice3 ([secondary](https://techbeat.co/story/open-tts-leaderboard-benchmarks-multilingual-speech-speed-and-voice-cloning)) | – | Intelligibility, not naturalness. Covers up to 35 languages (ZTTS2) incl. fil, uk, bg, ms |
| Papers | [Indic preference study](https://arxiv.org/abs/2604.21481) (10 languages, 120k comparisons); [MINT-Bench](https://arxiv.org/abs/2604.17958) (10 languages, instruction-following) | Gemini 2.5 Pro TTS reportedly first in 9 of 10 Indic languages **(unverified, search summary)** | Open models "competitive" on MINT-Bench | Tables not read |

**Time to first audio, where published.** Inworld TTS-2: 100 ms P90; Flash 20 ms (server-side). ElevenLabs Flash v2.5: ~100 ms. Rime Mist v3: ~37 ms P50 (vendor). Murf Falcon: <100 ms. Fish Drama 3 / S2 Pro: <100 ms / ~100 ms on an H200. CosyVoice3: 150 ms. VibeVoice-Realtime: ~300 ms. None of Azure, Google, Polly, OpenAI, Cartesia, Deepgram or MiniMax publishes a figure (sources in §2–§3). These are vendor numbers measured on different bases, so they cannot be compared directly.

**Limits.** No public human-preference or MOS evidence was found for ur, lv, lt, sw, ky, uz, kk, si, ha, yo, tl, bn or ta (Indic Parler's self-reported Native Speaker Score is the exception: Urdu 77.75, Tamil 75.48 ([card](https://huggingface.co/ai4bharat/indic-parler-tts))). Vendor WER tables (VoxCPM2, Supertonic) are self-reported. A declared language says nothing about quality. Inworld's own tier 3 is "not evaluated". **Narrowband / 8 kHz is out of scope.** No 2025–2026 study of TTS at telephony bandwidth was found, and the leaderboards evaluate full-band audio ([Open TTS Leaderboard](https://github.com/huggingface/open-tts-leaderboard); [Picovoice on PESQ/POLQA](https://picovoice.ai/blog/measuring-tts-quality/)). If narrowband ever matters, it needs a local test with PESQ/POLQA in NB mode, or listening after resampling and a G.711 pass.

---

## 7. Candidates for units engines and adapters

These are candidates for separate tasks, not a recommendation for any consumer.

| Candidate | Kind | Why, in one line |
|---|---|---|
| Piper: commercial voice set, pinned revision, MODEL_CARD shipped | fix to existing engine | Replace `lessac`, irina and ruslan with whole-chain-commercial voices, so the engine's default is licence-clean and reproducible |
| Silero `v5_cis_base` | fix to existing engine | The only MIT Silero model; covers ru, uk, uz, kk and **ky**, which few others cover commercially. Needs stress handling |
| vLLM-Omni as a GPU engine | config-only engine | One OpenAI-shaped server for VoxCPM2, Qwen3-TTS, CosyVoice3 and Chatterbox; might replace the custom VoxCPM server where cloning knobs aren't needed |
| LocalAI (or Kokoro-FastAPI) as a CPU engine | config-only engine | OpenAI-shaped CPU serving for Piper, Kokoro, Supertonic, Pocket TTS and NeuTTS without a units-written server |
| ZONOS3-Mini | config-only engine | Apache-2.0, 43 languages incl. ur, bn, tl, ms, ta; built-in `/v1/audio/speech`; CPU via ggml |
| sherpa-onnx VITS wrapper | needs development | Commercial CPU voices for lv, lt, bg, ro, uk, kk and the CC-BY-SA bn, ta, si, all through one runtime |
| Indic Parler-TTS / maya2-native | needs development / config | Commercial South Asian coverage (ur, bn, hi, ta); maya2 already ships an OpenAI endpoint |
| Inworld adapter | needs development (cloud) | Widest commercial dialect coverage (arz, afb, ary, ar-IQ), plus si and ky; lowest published TTFA and a low price |
| Alibaba DashScope via LiteLLM | verify config | LiteLLM code appears to route it; leads the AA arena and is strong on Cantonese |
| Spitch adapter | needs development (cloud) | The only provider found with yo and ha as primary languages; no pricing or API shape published |

---

## 8. Open questions

| # | Question | Why it matters |
|---|---|---|
| 1 | Where do units' VoxCPM2 narrator reference samples come from, and under what rights? | A cloned voice inherits the sample's rights, and the VoxCPM card bans impersonation |
| 2 | Does Silero sell a commercial licence for its NC models, and at what price? | Only email or Telegram contact is offered; no public terms found |
| 3 | Do the LiteLLM version units uses and its `gemini/` path route `gemini-3.8-flash-tts`, and does `dashscope` TTS work end to end? | The two docs-vs-code discrepancies decide whether these are config or dev |
| 4 | Does streaming survive LiteLLM for Azure, Polly and Chirp? | Time to first audio through the switch is unmeasured |
| 5 | ~~Which ElevenLabs plan grants commercial TTS use?~~ | Answered in §3a: Starter and up; the free plan is non-commercial |
| 6 | What do Supertonic 3 (OpenRAIL-M), NVIDIA OML, the IIT Madras IndicTTS licence and NeuTTS Nano actually say? | All are rated commercial here on label alone; the texts were not read in full |
| 7 | Is Fish Drama 3 servable on current vLLM-Omni? | The notes conflict |
| 8 | Per-language quality for the long tail (ur, lv, lt, sw, ky, uz, kk, si, ha, yo, tl) | No public evidence beyond WER; a local listening probe would be the only source |
| 9 | Telephony terms for Deepgram, MiniMax, Mistral, Murf, Rime, Sarvam, Yandex, Groq | Unread or unreachable pages. Azure, Google and ElevenLabs are read in detail in §3a |
| 10 | Does ar_JO-clartts speak MSA or Classical Arabic, and VoxCPM2's Arabic speak any dialect? | Decides MSA and dialect rows |

---

## Conclusion

The map shifts where the work lies. For most of the probe set, the hard part is no longer whether TTS *exists* for a language. It is whether a given option's *weights and voices* are commercially clean, and that check turned up problems in units' own defaults before anywhere else. The OpenAI-shaped switch is in good shape: LiteLLM plus two general servers (vLLM-Omni on GPU, LocalAI on CPU) bring most strong cloud and open options in as config. What remains to build is small and specific: Silero, sherpa-onnx voices, Inworld, and a few regional services.

Two caveats run under every row. Cloud TTS churns fast: four services closed in twelve months, and OpenAI's own speech models end on 2027-01-06. Quality evidence also stops at roughly ten large languages. Below that line, choosing between options for Yoruba, Hausa, Sinhala or the Arabic dialects comes down to whether a commercial option exists at all, and then to listening to it yourself.
