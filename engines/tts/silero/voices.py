"""The Silero voice table, kept importable without torch.

server.py builds its VOICES from here at import time; the gate's tests import
this file directly, so it must stay stdlib-only (the gate's image has no
torch, no fastapi).

The model is `v5_cis_base_nostress`, the only Silero TTS family under MIT
(https://github.com/snakers4/silero-models/blob/master/LICENSE_CIS). Every
other Silero TTS model, the `v4_ru` and `v3_en` this engine loaded before
included, is non-commercial, so they are gone and English with them: Silero
publishes no MIT English model.

Speakers are those the silero-models README lists for the v5 CIS base models.
Each speaks its own language under its own id (`kaz_zhadyra`), and the same
voice speaks Russian under a `ru_` prefix (`ru_zhadyra`) — the README says so
for "all of these speakers", and its notebook recommends the native id for the
native language. Genders are hand-annotated because the engine reports none:
from the speaker's given name where that name is unambiguous, empty where it
is not — a gender is only known for sure after someone listens, and an empty
one is honest where a guess is not.
"""

MODEL = "v5_cis_base_nostress"

# Silero's language code → the code /voices reports. /voices speaks BCP 47
# like the other engines (piper says "ru"): the two-letter ISO 639-1 code
# where one exists, the three-letter ISO 639-3 code otherwise. Silero's own
# codes are three-letter and mostly ISO 639-3, except Erzya: Silero writes
# `erz`, ISO 639-3 is `myv`.
SILERO_TO_BCP47 = {
    "aze": "az", "hye": "hy", "bak": "ba", "bel": "be", "kat": "ka",
    "kbd": "kbd", "kaz": "kk", "xal": "xal", "kir": "ky", "mdf": "mdf",
    "tgk": "tg", "tat": "tt", "udm": "udm", "uzb": "uz", "ukr": "uk",
    "kjh": "kjh", "chv": "cv", "erz": "myv", "sah": "sah",
}

# (silero speaker id, gender). The id's prefix is the speaker's language.
# Empty gender: the name alone does not settle it (gamat, miyau, kejilgan,
# sibday) — fill in after listening.
SPEAKERS = [
    ("aze_gamat", ""),
    ("hye_zara", "female"),
    ("bak_aigul", "female"),
    ("bak_alfia", "female"),
    ("bak_alfia2", "female"),
    ("bak_miyau", ""),
    ("bak_ramilia", "female"),
    ("bel_anatoliy", "male"),
    ("bel_dmitriy", "male"),
    ("bel_larisa", "female"),
    ("kat_vika", "female"),
    ("kbd_eduard", "male"),
    ("kaz_zhadyra", "female"),
    ("kaz_zhazira", "female"),
    ("xal_kejilgan", ""),
    ("xal_kermen", "female"),
    ("kir_nurgul", "female"),
    ("mdf_oksana", "female"),
    ("tgk_onaoy", "female"),
    ("tgk_safarhuja", "male"),
    ("tat_albina", "female"),
    ("tat_marat", "male"),
    ("udm_bogdan", "male"),
    ("uzb_saida", "female"),
    ("ukr_igor", "male"),
    ("ukr_roman", "male"),
    ("kjh_karina", "female"),
    ("kjh_sibday", ""),
    ("chv_ekaterina", "female"),
    ("erz_alexandr", "male"),
    ("sah_zinaida", "female"),
]

# Speakers the model has no `ru_` twin for: its speaker list (60 ids, read
# from the model on 2026-12-06) lacks ru_anatoliy and ru_larisa, though the
# silero-models README says every speaker comes again with a ru_ prefix.
NO_RU_TWIN = {"bel_anatoliy", "bel_larisa"}

# Languages for which v5_cis_base_nostress still expects a stress mark on
# every word (the README: "ONLY for slavic languages (i.e. ru, bel, ukr)"),
# mapped to the silero-stress accentor that places them.
STRESSED = {"ru": "ru", "be": "bel", "uk": "ukr"}

# Configuration of the engine before v5: it named the v3_en speaker and its
# gender. Both went with English; set, they mean a deployment still expects an
# English voice, and the start fails so the operator reads why.
RETIRED_ENV = ("SILERO_SPEAKER_EN", "SILERO_GENDER_EN")


def build_voices() -> dict:
    """Return {voice id: {"lang", "gender"}} — every speaker under its own
    id in its own language, and again under `ru_<name>` in Russian, where
    the model has that twin (NO_RU_TWIN lists those it lacks)."""
    voices = {}
    for sid, gender in SPEAKERS:
        prefix, name = sid.split("_", 1)
        voices[sid] = {"lang": SILERO_TO_BCP47[prefix], "gender": gender}
        if sid not in NO_RU_TWIN:
            voices[f"ru_{name}"] = {"lang": "ru", "gender": gender}
    return voices


def retired_env(environ) -> list[str]:
    """The retired variables set (non-empty) in environ."""
    return [k for k in RETIRED_ENV if environ.get(k)]
