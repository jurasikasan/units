# The voices of this unit

Upstream ships reference voices for ten languages. These give ru, uk, bg, pl,
nl, ar, ja, el, he, sv, da, cs, hu, ro, id and tl a native speaker, so ZONOS3-Mini reads them as a speaker of the
language rather than an American reading a script (UNIT-192: route_tester
heard the stand-ins babble with English fragments on short phrases, and the
same engine speak intelligibly with a native clip), and French, which has a
man's voice upstream, a woman's. `ru_pavel`, `ru_vera`, `uk_oksana` and
`bg_boyan` were chosen and checked for licence by route_tester; the pl, nl and
ar clips by us (UNIT-211), each 60–74 s into a LibriVox chapter, a single reader, and
kept only once route_tester's director lines spoken in it came through G.711
A-law understood by whisper large-v3. The ids are ours; the names are not the
readers'. Gender is the reader's, judged by pitch (median F0 below 120 Hz
male, above 190 Hz female).

`bg_rada`, `fr_claire` (UNIT-211) and `uk_taras` (UNIT-225) are cut from pause
to pause, 11-14 s, out of prose only: a rhyme moves the stress of a word, and
the clip decides how the voice speaks. A person chose them by ear, gender
included, and so the ja, el, he, sv, da, cs, hu, ro, id and tl voices and `nl_sanne`
(UNIT-211), whose languages that person does not speak: an accent would have
been missed; `bg_rada`'s reader has a low voice for a woman, about 182 Hz.

| voice | file | what it is | licence |
|---|---|---|---|
| `ru_pavel` (m) | `Russian/Pavel_ru_M_1.wav` | Made by VoxCPM2 voice design on our GPU host from a description only: "a calm adult male native Russian speaker, clear neutral voice, close microphone, quiet room". 48 kHz mono, 8.3 s. No person's voice behind it. | Output of an Apache-2.0 model |
| `ru_vera` (f) | `Russian/Vera_ru_F_1.wav` | The same, "a calm adult female native Russian speaker, …". 48 kHz mono, 8.6 s. | Output of an Apache-2.0 model |
| `uk_oksana` (f) | `Ukrainian/Oksana_uk_F_1.wav` | 60–74 s of LibriVox's *Українські народні казки* (Ukrainian Folk Tales), chapter 02, archive.org item `folk_tales_2412_librivox`, file `yakivanzrobyvchudesne_02_hnatiuk_64kb.mp3`; 24 kHz mono, 14 s. | Public Domain Mark 1.0 (the item's licence) |
| `uk_taras` (m) | `Ukrainian/Taras_uk_M_1.wav` | 14.95–28.43 s of LibriVox's *Fables by Glibov* (Leonid Glibov), the foreword, read by radar, archive.org item `fables_glibov_1212_librivox`, file `baiky_000_glibov_64kb.mp3`; 24 kHz mono, 13.5 s. The reader misplaces some stresses. | CC0 1.0 (the item's licence) |
| `bg_boyan` (m) | `Bulgarian/Boyan_bg_M_1.wav` | 60–74 s of LibriVox's *Staroplaninski legendi* (Yordan Yovkov), chapter 01, archive.org item `staroplaninski_legendi_eu_0812_librivox-1`, file `staroplaninskilegendi_01_yovkov_64kb.mp3`; 24 kHz mono, 14 s. | Public domain (the item's licence) |
| `bg_rada` (f) | `Bulgarian/Rada_bg_F_1.wav` | 5.87–18.53 s of LibriVox's *Epopeya na zabravenite* (Ivan Vazov), chapter 09, the spoken introduction before the verse, read by Rapunzelina, archive.org item `epopeyanazabravenite_1608_librivox`, file `epopeyanazabravenite_09_vazov_64kb.mp3`; 24 kHz mono, 12.7 s. | Public Domain Mark 1.0 (the item's licence) |
| `pl_jan` (m) | `Polish/Jan_pl_M_1.wav` | 60–74 s of LibriVox's *Sklepy cynamonowe* (Bruno Schulz), chapter 02 "Nawiedzenie", archive.org item `sklepy_cynamonowe_1004_librivox`, file `sklepy_cynamonowe_02_schulz_64kb.mp3`; 24 kHz mono, 14 s. | Public domain (the item's licence) |
| `pl_zofia` (f) | `Polish/Zofia_pl_F_1.wav` | 60–74 s of LibriVox's *Wampir* (Władysław Reymont), chapter 02, archive.org item `wampir_1309_librivox`, file `wampir_02_reymont_64kb.mp3`; 24 kHz mono, 14 s. | Public Domain Mark 1.0 (the item's licence) |
| `nl_daan` (m) | `Dutch/Daan_nl_M_1.wav` | 60–74 s of LibriVox's *Hoe hij raad van Indië werd* (P. A. Daum), read by Marcel Coenders, chapter 02, archive.org item `hoe_hij_raad_van_indie_werd_1810_librivox`, file `hoehijraadvanindiewerd_02_daum_128k_64kb.mp3`; 24 kHz mono, 14 s. | Public Domain Mark 1.0 (the item's licence) |
| `ar_karim` (m) | `Arabic/Karim_ar_M_1.wav` | 60–74 s of LibriVox's *Adab al-Dunya wa al-Din* (al-Mawardi), read by Youssef Safiljil, chapter 01, archive.org item `kitab_adab_dunya_1107_librivox`, file `adabaldunyawaldin_01_almawardi_64kb.mp3`; 24 kHz mono, 14 s. | Public Domain Mark 1.0 (the item's licence) |
| `ar_layla` (f) | `Arabic/Layla_ar_F_1.wav` | 60–74 s of LibriVox's *Kalila wa Dimna* (Ibn al-Muqaffaʿ), chapter 02, archive.org item `kalilawadimna_2608_librivox`, file `kalilawadimna_02_ibnalmuqaffa_64kb.mp3`; 24 kHz mono, 14 s. | Public Domain Mark 1.0 (the item's licence) |
| `fr_claire` (f) | `French/Claire_fr_F_1.wav` | 177.88–190.90 s of LibriVox's *Les Quatre filles du docteur Marsch* (Louisa May Alcott, translated by P.-J. Stahl), chapter 07, read by Christiane Jehanne, archive.org item `quatrefillesdrmarsch_alcott_2107_librivox`, file `quatrefillesdrmarsch_07_alcott_64kb.mp3`; 24 kHz mono, 13 s. | Public Domain Mark 1.0 (the item's licence) |
| `ja_hana` (f) | `Japanese/Hana_ja_F_1.wav` | 123.97–137.08 s of LibriVox's *Oku no Hosomichi* (Matsuo Basho), read by kaseumin, archive.org item `oku_no_hosomichi_librivox`, file `okunohosomichi_10-18_basho_64kb.mp3`; 24 kHz mono, 13.1 s. | Public Domain (the item's licence) |
| `ja_kenji` (m) | `Japanese/Kenji_ja_M_1.wav` | 10.66–23.43 s of LibriVox's *Kokoro* (Natsume Soseki), read by ekzemplaro, archive.org item `kokoro_natsume_um_librivox`, file `kokoro_002_natsume_64kb.mp3`; 24 kHz mono, 12.8 s. | Public Domain Mark 1.0 (the item's licence) |
| `el_eleni` (f) | `Greek/Eleni_el_F_1.wav` | 176.51–188.70 s of LibriVox's *Paramythi horis onoma* (Penelope Delta), read by Rapunzelina, who reads `bg_rada` too, archive.org item `Paramythi_horis_onoma_1303_librivox`, file `paramythihorisonoma_02_delta_64kb.mp3`; 24 kHz mono, 12.2 s. | Public Domain Mark 1.0 (the item's licence) |
| `he_noa` (f) | `Hebrew/Noa_he_F_1.wav` | 36.07–49.17 s of LibriVox's *Bible (Hebrew) 02: The Book of Exodus*, read by DariaG, archive.org item `bible_hebrew_exodus_2304_librivox`, file `exodus_05_hebrewbible_64kb.mp3`; 24 kHz mono, 13.1 s. | Public Domain (the item names no licence; LibriVox's page for it: recordings are public domain in the USA) |
| `he_eitan` (m) | `Hebrew/Eitan_he_M_1.wav` | 69.54–80.96 s of LibriVox's *The Blind* (Steinberg), read by Guy Lederfein, archive.org item `blind_2103_librivox`, file `blind_02_steinberg_64kb.mp3`; 24 kHz mono, 11.4 s. | Public Domain Mark 1.0 (the item's licence) |
| `sv_astrid` (f) | `Swedish/Astrid_sv_F_1.wav` | 151.34–163.65 s of LibriVox's *Valda berättelser* (Selma Lagerlöf), read by Anna Sofia Andersson, archive.org item `valda_berattelser_2304_librivox`, file `valdaberattelser_01_lagerlof_64kb.mp3`; 24 kHz mono, 12.3 s. | Public Domain (the item names no licence; LibriVox's page for it: recordings are public domain in the USA) |
| `sv_nils` (m) | `Swedish/Nils_sv_M_1.wav` | 202.16–213.20 s of LibriVox's *Baron Olson och andra historier* (Sigge Strömberg), read by Lars Rolander, archive.org item `baronolson_1309_librivox`, file `baronolson_02_stroemberg_64kb.mp3`; 24 kHz mono, 11.0 s. | Public Domain Mark 1.0 (the item's licence) |
| `da_freja` (f) | `Danish/Freja_da_F_1.wav` | 89.64–101.91 s of LibriVox's *Gullivers Rejser* (Jonathan Swift), read by Lulularsen, archive.org item `gullivers_rejser_1503_librivox`, file `gullivers_rejser_02_swift_64kb.mp3`; 24 kHz mono, 12.3 s. | Public Domain Mark 1.0 (the item's licence) |
| `da_mikkel` (m) | `Danish/Mikkel_da_M_1.wav` | 187.77–200.83 s of LibriVox's *Fem Uger i Ballon* (Jules Verne), read by Kristoffer Hunsdahl, archive.org item `fem_uger_i_ballon_librivox`, file `fem_uger_i_ballon_02_03_verne_64kb.mp3`; 24 kHz mono, 13.1 s. | Public Domain (the item's licence) |
| `cs_tereza` (f) | `Czech/Tereza_cs_F_1.wav` | 118.46–130.01 s of LibriVox's *Krysař* (Viktor Dyk), read by Kudrna, archive.org item `krysar_2007_librivox`, file `krysar_02_dyk_64kb.mp3`; 24 kHz mono, 11.5 s. | Public Domain Mark 1.0 (the item's licence) |
| `hu_ilona` (f) | `Hungarian/Ilona_hu_F_1.wav` | 63.13–76.13 s of LibriVox's *Egri csillagok* (Géza Gárdonyi), read by Diana Majlinger, archive.org item `egri_csillagok_1101_librivox`, file `egricsillagok_02_gardonyi_64kb.mp3`; 24 kHz mono, 13.0 s. | Public Domain Mark 1.0 (the item's licence) |
| `ro_ioana` (f) | `Romanian/Ioana_ro_F_1.wav` | 121.09–132.78 s of LibriVox's *Cartea de Aur* (Alexandru Macedonski), read by Gabriela Oprea, archive.org item `carteadeaur_2110_librivox`, file `carteadeaur_02_macedonski_64kb.mp3`; 24 kHz mono, 11.7 s. | Public Domain Mark 1.0 (the item's licence) |
| `id_dewi` (f) | `Indonesian/Dewi_id_F_1.wav` | 119.18–131.22 s of LibriVox's *Mengelilingi Doenia Dalam 80 Hari* (Jules Verne), read by Elvy Liu, archive.org item `mengelilingi_doenia_dalam_80_hari_2212_librivox`, file `80hari_06_verne_64kb.mp3`; 24 kHz mono, 12.0 s. | Public Domain (the item names no licence; LibriVox's page for it: recordings are public domain in the USA) |
| `tl_luz` (f) | `Tagalog/Luz_tl_F_1.wav` | 72.31–85.43 s of LibriVox's *Nang Bata Pa Kami* (Medrano), read by mlcui, archive.org item `nang_bata_pa_kami_1501_librivox`, file `nangbatapakami_01_medrano_64kb.mp3`; 24 kHz mono, 13.1 s. | Public Domain Mark 1.0 (the item's licence) |
| `nl_sanne` (f) | `Dutch/Sanne_nl_F_1.wav` | 72.55–84.46 s of LibriVox's *Een Coquette Vrouw* (Carry van Bruggen), read by Carola Janssen, archive.org item `een_coquette_vrouw_2102_librivox`, file `coquettevrouw_02_bruggen_64kb.mp3`; 24 kHz mono, 11.9 s. | Public Domain Mark 1.0 (the item's licence) |

Beside each clip, `.codes.npy` (int32 `[frames, 10]`, the reference codes) and
`.embedding.npy` (float32 `[192]`, the speaker embedding) are made from it by
upstream's own encoders (`zac-encoder-cli` with `zac-encoder.gguf` +
`ssl-teacher.gguf`, `spk-encoder-cli` with `spk-encoder.gguf`) at the pinned
code and weights revisions, by `../encode_voices.sh`. They are derived from
the clip and carry its terms. The encoders are not in the serving image.
