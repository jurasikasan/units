import ast
import os
import shutil
import struct
import tempfile
import types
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


HERE = os.path.dirname(os.path.abspath(__file__))
OURS = os.path.join(HERE, "voices")


def ours():
    """Clip paths under voices/ in this unit, relative to it."""
    out = []
    for root, _, files in os.walk(OURS):
        out += [os.path.relpath(os.path.join(root, f), OURS) for f in files
                if f.endswith(voices.AUDIO_EXT)]
    return sorted(out)


def npy_header(path):
    """(dtype descr, shape) of a .npy file, read without numpy."""
    with open(path, "rb") as f:
        magic = f.read(6)
        if magic != b"\x93NUMPY":
            raise ValueError(f"{path}: not a .npy file")
        major = f.read(2)[0]
        n = struct.unpack("<H" if major == 1 else "<I", f.read(2 if major == 1 else 4))[0]
        h = ast.literal_eval(f.read(n).decode("latin1"))
    return h["descr"], tuple(h["shape"]), h["fortran_order"]


def listed():
    here = os.path.dirname(os.path.abspath(__file__))
    with open(os.path.join(here, "voices.txt"), encoding="utf-8") as f:
        rows = [line.strip() for line in f if line.strip() and not line.startswith("#")]
    return [stem + "." + ext for stem, ext in (r.split("|") for r in rows)]


def tree(paths, sources=None):
    d = tempfile.mkdtemp()
    if sources is not None:
        shutil.copy(sources, os.path.join(d, voices.SOURCES_FILE))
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
    """The tree the image holds: upstream's presets and ours side by side."""

    def setUp(self):
        self.presets = voices.scan(tree(listed() + ours(), os.path.join(OURS, "SOURCES")))
        self.voices = voices.build(self.presets)

    def test_all_54_presets_parse(self):
        self.assertEqual(len(self.presets), 54)
        self.assertEqual(self.presets["imogen"].gender, "female")
        self.assertEqual(self.presets["haoran"].lang, "zh")

    def test_native_voice_in_its_own_language(self):
        v = self.voices["en_cillian"]
        self.assertTrue(v.native)
        self.assertEqual(v.preset.upstream_id, README_IDS["English/Cillian_en-Irish_M_1.wav"])

    def test_native_voices_of_ours(self):
        want = {"ru_pavel": "male", "ru_vera": "female", "uk_oksana": "female", "bg_boyan": "male",
                "pl_jan": "male", "pl_zofia": "female", "nl_daan": "male", "nl_sanne": "female",
                "ar_karim": "male", "ar_layla": "female",
                "bg_rada": "female", "uk_taras": "male", "fr_claire": "female",
                "ja_hana": "female", "ja_kenji": "male", "el_eleni": "female", "he_noa": "female",
                "he_eitan": "male", "sv_astrid": "female", "sv_nils": "male", "da_freja": "female",
                "da_mikkel": "male", "cs_tereza": "female", "hu_ilona": "female", "ro_ioana": "female",
                "id_dewi": "female", "tl_luz": "female"}
        for vid, gender in want.items():
            v = self.voices[vid]
            self.assertTrue(v.native, vid)
            self.assertEqual(v.gender, gender, vid)
            self.assertNotEqual(v.source, voices.UPSTREAM_SOURCE[0], vid)
        self.assertIn("LibriVox", self.voices["uk_oksana"].source)
        self.assertIn("VoxCPM2", self.voices["ru_vera"].source)
        self.assertIn("LibriVox", self.voices["ar_layla"].source)

    def test_native_language_loses_its_stand_ins(self):
        for lang in voices.OURS:
            self.assertNotIn(f"{lang}_wyatt", self.voices)
            self.assertNotIn(f"{lang}_savannah", self.voices)

    def test_upstream_presets_name_upstream(self):
        v = self.voices["en_cillian"]
        self.assertEqual((v.source, v.licence), voices.UPSTREAM_SOURCE)

    def test_language_without_preset_gets_the_stand_ins(self):
        for lang in ("tr", "ur", "vi"):
            ids = sorted(i for i in self.voices if i.startswith(lang + "_"))
            self.assertEqual(ids, [f"{lang}_savannah", f"{lang}_wyatt"])
            self.assertFalse(self.voices[f"{lang}_wyatt"].native)

    def test_language_with_preset_gets_no_stand_in(self):
        self.assertNotIn("fr_wyatt", self.voices)
        self.assertIn("fr_gaspard", self.voices)
        self.assertEqual(self.voices["fr_gaspard"].source, voices.UPSTREAM_SOURCE[0])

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


class Modes(unittest.TestCase):
    def test_a_word_or_two_in_the_short_text_mode_first(self):
        v = {l: types.SimpleNamespace(lang=l) for l in ("ru", "he", "ja", "zh")}
        for lang, text, first in (("ru", "Эх…", "auto"), ("he", "שומעים אותי?", "auto"),
                                  ("he", "אני מבינה אתכם.", "off"), ("ru", "ничего не слышно.", "off"),
                                  ("ja", "こんにちは。", "auto"), ("zh", "是？", "auto"),
                                  ("ja", "すみません、聞き取れませんでした。", "off"), ("ja", "Hello.", "auto")):
            with self.subTest(text):
                self.assertEqual(voices.modes(v[lang], text), (first, "off" if first == "auto" else "auto"))


class Heads(unittest.TestCase):
    def test_every_language_by_upstreams_code(self):
        with tempfile.TemporaryDirectory() as d:
            for n in ("", "_zh", "_pt", "_he"):
                open(os.path.join(d, f"zonos3_mini_heads{n}.json"), "w").close()
            got = voices.heads(d, {"en", "zh", "pt", "he"})
            self.assertEqual({k: os.path.basename(v) for k, v in got.items()},
                             {"en_us": "zonos3_mini_heads.json", "cmn": "zonos3_mini_heads_zh.json",
                              "pt_br": "zonos3_mini_heads_pt.json", "he": "zonos3_mini_heads_he.json"})
            with self.assertRaisesRegex(ValueError, "'ru'"):
                voices.heads(d, {"en", "ru"})


class Reading(unittest.TestCase):
    """What goes upstream for a voice and a text (UNIT-246)."""

    def setUp(self):
        self.voices = voices.build(voices.scan(tree(listed() + ours(), os.path.join(OURS, "SOURCES"))))

    def read(self, vid, text):
        return voices.reading(self.voices[vid], text)

    def test_english_in_a_voice_not_written_in_latin(self):
        for vid in ("ru_vera", "uk_oksana", "bg_boyan", "ar_karim", "zh_haoran", "ur_wyatt"):
            self.assertEqual(self.read(vid, "Sorry, I only speak Russian."), ("en_us", True), vid)
        self.assertEqual(self.read("ru_vera", "OK, 42!"), ("en_us", True))

    def test_a_voice_in_its_own_language_is_as_it_was(self):
        for vid, text, want in (
            ("ru_vera", "Здравствуйте, это короткий тестовый звонок.", ("ru", True)),
            ("ru_vera", "Откройте WhatsApp.", ("ru", True)),
            ("ru_vera", "42", ("ru", True)),
            ("ur_wyatt", "یہ ٹیسٹ کال ہے۔", ("ur", False)),
            ("en_savannah", "Hello.", ("en_us", True)),
            ("pl_jan", "Sorry, I only speak Polish.", ("pl", True)),
            ("tr_wyatt", "Merhaba, nasılsınız?", ("tr", False)),
        ):
            self.assertEqual(self.read(vid, text), want, (vid, text))

    def test_not_latin_languages_are_declared(self):
        self.assertLessEqual(voices.NOT_LATIN, set(voices.DECLARED))


class Codes(unittest.TestCase):
    def test_upstream_codes(self):
        self.assertEqual(voices.upstream_code("en"), "en_us")
        self.assertEqual(voices.upstream_code("zh"), "cmn")
        self.assertEqual(voices.upstream_code("ru"), "ru")

    def test_declared_is_43(self):
        self.assertEqual(len(voices.DECLARED), 43)
        self.assertEqual(len(set(voices.DECLARED)), 43)


class OurVoices(unittest.TestCase):
    """What ships from voices/ in this unit: every clip with its origin, and
    the codes and embedding upstream's encoders made of it (encode_voices.sh)."""

    def test_twenty_seven_clips(self):
        self.assertEqual(len(ours()), 27)

    def test_every_clip_has_a_source_line(self):
        sources = voices.read_sources(os.path.join(OURS, "SOURCES"))
        self.assertEqual(sorted(sources), ours())

    def test_codes_and_embedding_beside_each_clip(self):
        for rel in ours():
            stem = os.path.join(OURS, os.path.splitext(rel)[0])
            descr, shape, fortran = npy_header(stem + ".codes.npy")
            self.assertEqual((descr, len(shape), shape[1], fortran), ("<i4", 2, 10, False), rel)
            self.assertGreater(shape[0], 100, rel)
            descr, shape, _ = npy_header(stem + ".embedding.npy")
            self.assertEqual((descr, shape), ("<f4", (192,)), rel)


class Scan(unittest.TestCase):
    def test_bad_stem_is_loud(self):
        with self.assertRaises(ValueError):
            voices.scan(tree(["English/whatever.wav"]))

    def test_our_clip_without_source_is_loud(self):
        with self.assertRaises(ValueError):
            voices.scan(tree(["Russian/Pavel_ru_M_1.wav"]))

    def test_source_for_a_missing_clip_is_loud(self):
        with self.assertRaises(ValueError):
            voices.scan(tree(["English/Wyatt_en-American_M_1.ogg"], os.path.join(OURS, "SOURCES")))

    def test_unknown_directory_is_loud(self):
        with self.assertRaises(ValueError):
            voices.scan(tree(["Latvian/Anna_lv_F_1.wav"]))


if __name__ == "__main__":
    unittest.main()
