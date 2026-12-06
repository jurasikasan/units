# The voices of this unit

Upstream ships reference voices for ten languages. These four give ru, uk and
bg a native speaker, so ZONOS3-Mini reads them as a speaker of the language
rather than an American reading a script (UNIT-192: route_tester heard the
stand-ins babble with English fragments on short phrases, and the same engine
speak intelligibly with a native clip). The clips were chosen and checked for
licence by route_tester; the ids are ours.

| voice | file | what it is | licence |
|---|---|---|---|
| `ru_pavel` (m) | `Russian/Pavel_ru_M_1.wav` | Made by VoxCPM2 voice design on our GPU host from a description only: "a calm adult male native Russian speaker, clear neutral voice, close microphone, quiet room". 48 kHz mono, 8.3 s. No person's voice behind it. | Output of an Apache-2.0 model |
| `ru_vera` (f) | `Russian/Vera_ru_F_1.wav` | The same, "a calm adult female native Russian speaker, …". 48 kHz mono, 8.6 s. | Output of an Apache-2.0 model |
| `uk_oksana` (f) | `Ukrainian/Oksana_uk_F_1.wav` | 60–74 s of LibriVox's *Українські народні казки* (Ukrainian Folk Tales), chapter 02, archive.org item `folk_tales_2412_librivox`, file `yakivanzrobyvchudesne_02_hnatiuk_64kb.mp3`; 24 kHz mono, 14 s. | Public Domain Mark 1.0 (the item's licence) |
| `bg_boyan` (m) | `Bulgarian/Boyan_bg_M_1.wav` | 60–74 s of LibriVox's *Staroplaninski legendi* (Yordan Yovkov), chapter 01, archive.org item `staroplaninski_legendi_eu_0812_librivox-1`, file `staroplaninskilegendi_01_yovkov_64kb.mp3`; 24 kHz mono, 14 s. | Public domain (the item's licence) |

Beside each clip, `.codes.npy` (int32 `[frames, 10]`, the reference codes) and
`.embedding.npy` (float32 `[192]`, the speaker embedding) are made from it by
upstream's own encoders (`zac-encoder-cli` with `zac-encoder.gguf` +
`ssl-teacher.gguf`, `spk-encoder-cli` with `spk-encoder.gguf`) at the pinned
code and weights revisions, by `../encode_voices.sh`. They are derived from
the clip and carry its terms. The encoders are not in the serving image.
