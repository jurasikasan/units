import sys
import unittest

from text import ALPHABETS
from voices import (
    MODEL, NO_RU_TWIN, RETIRED_ENV, SILERO_TO_BCP47, SPEAKERS, STRESSED, build_voices,
    retired_env,
)


class BuildVoicesTest(unittest.TestCase):
    def test_module_does_not_import_torch(self):
        # The gate's image has no torch at all; server.py is not importable
        # there, which is exactly why the voice table lives in voices.py.
        self.assertNotIn("torch", sys.modules)

    def test_model_is_the_mit_one(self):
        # AC: only v5_cis_base(_nostress) — the MIT family (LICENSE_CIS).
        self.assertEqual(MODEL, "v5_cis_base_nostress")

    def test_old_voice_ids_and_english_are_gone(self):
        voices = build_voices()
        for old in ("aidar", "baya", "kseniya", "xenia", "eugene", "en_0"):
            self.assertNotIn(old, voices)
        self.assertNotIn("en", {v["lang"] for v in voices.values()})

    def test_speakers_are_the_readme_ones(self):
        # Pinned from the silero-models README table of v5 CIS base models,
        # not read back out of SPEAKERS' own construction.
        self.assertEqual({s for s, _ in SPEAKERS}, {
            "aze_gamat", "hye_zara", "bak_aigul", "bak_alfia", "bak_alfia2",
            "bak_miyau", "bak_ramilia", "bel_anatoliy", "bel_dmitriy",
            "bel_larisa", "kat_vika", "kbd_eduard", "kaz_zhadyra",
            "kaz_zhazira", "xal_kejilgan", "xal_kermen", "kir_nurgul",
            "mdf_oksana", "tgk_onaoy", "tgk_safarhuja", "tat_albina",
            "tat_marat", "udm_bogdan", "uzb_saida", "ukr_igor", "ukr_roman",
            "kjh_karina", "kjh_sibday", "chv_ekaterina", "erz_alexandr",
            "sah_zinaida",
        })

    def test_every_speaker_twice_native_and_russian(self):
        voices = build_voices()
        # 60: the model's own speaker list, read 2026-12-06 — two of the
        # Belarusian speakers have no ru_ twin.
        self.assertEqual(len(voices), 60)
        self.assertEqual(NO_RU_TWIN, {"bel_anatoliy", "bel_larisa"})
        self.assertNotIn("ru_anatoliy", voices)
        self.assertIn("ru_dmitriy", voices)
        self.assertEqual(voices["kaz_zhadyra"]["lang"], "kk")
        self.assertEqual(voices["ru_zhadyra"]["lang"], "ru")
        self.assertEqual(voices["erz_alexandr"]["lang"], "myv")
        for sid, gender in SPEAKERS:
            self.assertEqual(voices[sid]["gender"], gender)
            if sid in NO_RU_TWIN:
                continue
            ru = "ru_" + sid.split("_", 1)[1]
            self.assertEqual(voices[ru]["gender"], gender)

    def test_genders_are_known_values(self):
        self.assertTrue({g for _, g in SPEAKERS} <= {"male", "female", ""})

    def test_every_language_has_an_alphabet(self):
        langs = {v["lang"] for v in build_voices().values()}
        self.assertEqual(langs, set(SILERO_TO_BCP47.values()) | {"ru"})
        self.assertEqual(langs, set(ALPHABETS))

    def test_stress_is_for_the_slavic_three(self):
        # README: nostress still wants stress ONLY for ru, bel, ukr.
        self.assertEqual(STRESSED, {"ru": "ru", "be": "bel", "uk": "ukr"})

    def test_retired_env_names_what_is_set(self):
        self.assertEqual(RETIRED_ENV, ("SILERO_SPEAKER_EN", "SILERO_GENDER_EN"))
        self.assertEqual(retired_env({}), [])
        self.assertEqual(retired_env({"SILERO_SPEAKER_EN": ""}), [])
        self.assertEqual(
            retired_env({"SILERO_SPEAKER_EN": "en_0", "X": "y"}),
            ["SILERO_SPEAKER_EN"],
        )


if __name__ == "__main__":
    unittest.main()
