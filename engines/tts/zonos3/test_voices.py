import os
import tempfile
import unittest

import voices

# The stems of gguf/voices/ at the pinned revision (voices.txt), and the ids
# its README gives them.
README_IDS = {
    "English/Cillian_en-Irish_M_1.wav": "default_2c5123a959875341",
    "English/Savannah_en-American_F_1.mp3": "default_de4d191ca7574982",
    "Mandarin Chinese/Haoran_zh-energetic_M_1.mp3": "default_d8a9b688b64e638d",
    "Telugu/Sravya_te_F_1.wav": "default_c3bb44b62cf13a5c",
}


def listed():
    here = os.path.dirname(os.path.abspath(__file__))
    with open(os.path.join(here, "voices.txt"), encoding="utf-8") as f:
        rows = [line.strip() for line in f if line.strip() and not line.startswith("#")]
    return [stem + "." + ext for stem, ext in (r.split("|") for r in rows)]


def tree(paths):
    d = tempfile.mkdtemp()
    for p in paths:
        full = os.path.join(d, p)
        os.makedirs(os.path.dirname(full), exist_ok=True)
        open(full, "wb").close()
        open(full.rsplit(".", 1)[0] + ".codes.npy", "wb").close()
    return d


class UpstreamIds(unittest.TestCase):
    def test_ids_match_upstream_readme(self):
        for rel, want in README_IDS.items():
            self.assertEqual(voices.upstream_id(rel), want, rel)


class Build(unittest.TestCase):
    def setUp(self):
        self.presets = voices.scan(tree(listed()))
        self.voices = voices.build(self.presets)

    def test_all_27_presets_parse(self):
        self.assertEqual(len(self.presets), 27)
        self.assertEqual(self.presets["imogen"].gender, "female")
        self.assertEqual(self.presets["haoran"].lang, "zh")

    def test_native_voice_in_its_own_language(self):
        v = self.voices["en_cillian"]
        self.assertTrue(v.native)
        self.assertEqual(v.preset.upstream_id, README_IDS["English/Cillian_en-Irish_M_1.wav"])

    def test_language_without_preset_gets_the_stand_ins(self):
        for lang in ("ru", "bg", "ur", "tl"):
            ids = sorted(i for i in self.voices if i.startswith(lang + "_"))
            self.assertEqual(ids, [f"{lang}_savannah", f"{lang}_wyatt"])
            self.assertFalse(self.voices[f"{lang}_wyatt"].native)

    def test_language_with_preset_gets_no_stand_in(self):
        self.assertNotIn("fr_wyatt", self.voices)
        self.assertIn("fr_gaspard", self.voices)

    def test_every_declared_language_has_a_voice(self):
        langs = {v.lang for v in self.voices.values()}
        self.assertEqual(langs, set(voices.DECLARED))

    def test_undeclared_language_is_refused_not_guessed(self):
        for vid in ("lv_wyatt", "sw_savannah", "kk_wyatt"):
            v, err = voices.resolve(self.voices, vid)
            self.assertIsNone(v)
            self.assertIn("not one ZONOS3-Mini declares", err)

    def test_unknown_voice(self):
        v, err = voices.resolve(self.voices, "ru_nobody")
        self.assertIsNone(v)
        self.assertIn("unknown voice", err)
        v, err = voices.resolve(self.voices, "alloy")
        self.assertIn("unknown voice", err)


class Codes(unittest.TestCase):
    def test_upstream_codes(self):
        self.assertEqual(voices.upstream_code("en"), "en_us")
        self.assertEqual(voices.upstream_code("zh"), "cmn")
        self.assertEqual(voices.upstream_code("ru"), "ru")

    def test_declared_is_43(self):
        self.assertEqual(len(voices.DECLARED), 43)
        self.assertEqual(len(set(voices.DECLARED)), 43)


class Scan(unittest.TestCase):
    def test_bad_stem_is_loud(self):
        with self.assertRaises(ValueError):
            voices.scan(tree(["English/whatever.wav"]))

    def test_unknown_directory_is_loud(self):
        with self.assertRaises(ValueError):
            voices.scan(tree(["Latvian/Anna_lv_F_1.wav"]))


if __name__ == "__main__":
    unittest.main()
