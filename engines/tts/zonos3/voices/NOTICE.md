# The voices of this unit

Upstream ships reference voices for ten languages. These give ru, uk, bg, pl,
nl and ar a native speaker, so ZONOS3-Mini reads them as a speaker of the
language rather than an American reading a script (UNIT-192: route_tester
heard the stand-ins babble with English fragments on short phrases, and the
same engine speak intelligibly with a native clip). The ru, uk and bg clips
were chosen and checked for licence by route_tester; the pl, nl and ar clips
by us (UNIT-211), each 60–74 s into a LibriVox chapter, a single reader, and
kept only once route_tester's director lines spoken in it came through G.711
A-law understood by whisper large-v3. The ids are ours; the names are not the
readers'. Gender is the reader's, judged by pitch (median F0 below 120 Hz
male, above 190 Hz female).

| voice | file | what it is | licence |
|---|---|---|---|
| `ru_pavel` (m) | `Russian/Pavel_ru_M_1.wav` | Made by VoxCPM2 voice design on our GPU host from a description only: "a calm adult male native Russian speaker, clear neutral voice, close microphone, quiet room". 48 kHz mono, 8.3 s. No person's voice behind it. | Output of an Apache-2.0 model |
| `ru_vera` (f) | `Russian/Vera_ru_F_1.wav` | The same, "a calm adult female native Russian speaker, …". 48 kHz mono, 8.6 s. | Output of an Apache-2.0 model |
| `uk_oksana` (f) | `Ukrainian/Oksana_uk_F_1.wav` | 60–74 s of LibriVox's *Українські народні казки* (Ukrainian Folk Tales), chapter 02, archive.org item `folk_tales_2412_librivox`, file `yakivanzrobyvchudesne_02_hnatiuk_64kb.mp3`; 24 kHz mono, 14 s. | Public Domain Mark 1.0 (the item's licence) |
| `bg_boyan` (m) | `Bulgarian/Boyan_bg_M_1.wav` | 60–74 s of LibriVox's *Staroplaninski legendi* (Yordan Yovkov), chapter 01, archive.org item `staroplaninski_legendi_eu_0812_librivox-1`, file `staroplaninskilegendi_01_yovkov_64kb.mp3`; 24 kHz mono, 14 s. | Public domain (the item's licence) |
| `pl_jan` (m) | `Polish/Jan_pl_M_1.wav` | 60–74 s of LibriVox's *Sklepy cynamonowe* (Bruno Schulz), chapter 02 "Nawiedzenie", archive.org item `sklepy_cynamonowe_1004_librivox`, file `sklepy_cynamonowe_02_schulz_64kb.mp3`; 24 kHz mono, 14 s. | Public domain (the item's licence) |
| `pl_zofia` (f) | `Polish/Zofia_pl_F_1.wav` | 60–74 s of LibriVox's *Wampir* (Władysław Reymont), chapter 02, archive.org item `wampir_1309_librivox`, file `wampir_02_reymont_64kb.mp3`; 24 kHz mono, 14 s. | Public Domain Mark 1.0 (the item's licence) |
| `nl_daan` (m) | `Dutch/Daan_nl_M_1.wav` | 60–74 s of LibriVox's *Hoe hij raad van Indië werd* (P. A. Daum), read by Marcel Coenders, chapter 02, archive.org item `hoe_hij_raad_van_indie_werd_1810_librivox`, file `hoehijraadvanindiewerd_02_daum_128k_64kb.mp3`; 24 kHz mono, 14 s. | Public Domain Mark 1.0 (the item's licence) |
| `ar_karim` (m) | `Arabic/Karim_ar_M_1.wav` | 60–74 s of LibriVox's *Adab al-Dunya wa al-Din* (al-Mawardi), read by Youssef Safiljil, chapter 01, archive.org item `kitab_adab_dunya_1107_librivox`, file `adabaldunyawaldin_01_almawardi_64kb.mp3`; 24 kHz mono, 14 s. | Public Domain Mark 1.0 (the item's licence) |
| `ar_layla` (f) | `Arabic/Layla_ar_F_1.wav` | 60–74 s of LibriVox's *Kalila wa Dimna* (Ibn al-Muqaffaʿ), chapter 02, archive.org item `kalilawadimna_2608_librivox`, file `kalilawadimna_02_ibnalmuqaffa_64kb.mp3`; 24 kHz mono, 14 s. | Public Domain Mark 1.0 (the item's licence) |

Beside each clip, `.codes.npy` (int32 `[frames, 10]`, the reference codes) and
`.embedding.npy` (float32 `[192]`, the speaker embedding) are made from it by
upstream's own encoders (`zac-encoder-cli` with `zac-encoder.gguf` +
`ssl-teacher.gguf`, `spk-encoder-cli` with `spk-encoder.gguf`) at the pinned
code and weights revisions, by `../encode_voices.sh`. They are derived from
the clip and carry its terms. The encoders are not in the serving image.
