import sys
import unittest

from text import MAX_CHARS, chunk, clean, has_letters, needs_accentor

STRESSED = {"ru": "ru", "be": "bel", "uk": "ukr"}


class CleanTest(unittest.TestCase):
    def test_latin_leaves_russian_text(self):
        self.assertEqual(clean("Скачайте ChatGPT сейчас", "ru"), "Скачайте сейчас")

    def test_english_to_a_russian_voice_has_no_letters_left(self):
        # The 400 for a language the voice does not speak, as before v5.
        self.assertFalse(has_letters(clean("Hello there, friend.", "ru")))  # english-check: data

    def test_stress_marks_digits_and_punctuation_stay(self):
        self.assertEqual(clean("к+ошка, 3 раза!", "ru"), "к+ошка, 3 раза!")

    def test_case_is_kept(self):
        self.assertEqual(clean("Привет", "ru"), "Привет")

    def test_uzbek_and_azerbaijani_keep_both_scripts(self):
        self.assertEqual(clean("Men бу", "uz"), "Men бу")
        self.assertEqual(clean("Mən Мән", "az"), "Mən Мән")

    def test_azerbaijani_dotted_capital_i(self):
        # "İ".lower() is two characters; it must not be dropped.
        self.assertEqual(clean("İş", "az"), "İş")

    def test_ukrainian_drops_russian_only_letters(self):
        self.assertEqual(clean("їжак ы", "uk"), "їжак")

    def test_own_scripts(self):
        self.assertEqual(clean("Ես abc", "hy"), "Ես")
        self.assertEqual(clean("მე abc", "ka"), "მე")

    def test_chuvash_latin_lookalikes_stay(self):
        # Silero's own Chuvash sample is typed with Latin ĕ and ă.
        self.assertEqual(clean("Эпĕ вăйă", "cv"), "Эпĕ вăйă")


    def test_silero_samples_pass_untouched(self):
        # One sample per language from Silero's examples_tts_cis notebook:
        # text the model's authors send must not lose a letter here.
        samples = {
            "az": "Mən hər səhər erkən qalxıb təzə hava ilə məşq edirəm.",
            "ba": "Күп балалыларға былайҙа сертификат бирелә бит.",
            "be": "В+ечарам +я любл+ю чыт+аць цік+авыя кн+ігі.",
            "cv": "Эпĕ ача чухнех пиччĕшсемпе юнашар кĕтӳльех вăйă вылянă.",
            "myv": "Монь веленек шачемсёномань панжовксонть кис эрьва кизонь.",
            "hy": "Ես շաբաթ օրերին սիրում եմ երկար զբոսնել անտառով:",
            "ka": "მე ძალიან მიყვარს ჩემი ოჯახის წევრებთან ერთად.",
            "kk": "Мен балалық шақта жаңа досдармен танысуды әбден ұнататынмын.",
            "kbd": "Сэ уиӀуанэ уашъхъэри унагъуэхэри сэбэп хъущтыр сыту щӀэлъэӀу.",
            "ky": "Мен мектепте окуп жүргөндө эң жакшы досум менен тааныштым.",
            "kjh": "Мин аал чоньчарға пастабахсынар хайдиғырам хынаңның хоный.",
            "mdf": "Монь тяштеть эзда кизонь карьхть сельметь кштинь аф лац.",
            "sah": "Мин бүгүн оройунан саһарҕа оонньуу сылдьан утуйбутум.",
            "tt": "Мин ерак түгел урман эчендә чиста һавада йөргәне яратам.",
            "tg": "Ман дар бораи хонаи нави худ дар канори дарё хондем.",
            "udm": "Мон ашалэ тӥлед нуналлы огы быдэсэ кошко учке.",
            "uk": "+Я з р+аннього дит+инства д+уже любл+ю сл+ухати к+азки.",
            "uz": "Men bolaligimda ko'pincha do'stlarim bilan futbol o'ynardim.",
            "xal": "Би эцкд сарин җилин дуулҗана хойр седклтә күрәм.",
            "ru": "В н+едрах т+ундры в+ыдры в г+етрах т+ырят в в+ёдра +ядра.",
        }
        for lang, text in samples.items():
            self.assertEqual(clean(text, lang), text, lang)


class NeedsAccentorTest(unittest.TestCase):
    def test_slavic_without_marks(self):
        for lang in ("ru", "be", "uk"):
            self.assertTrue(needs_accentor("кошка", lang, STRESSED), lang)

    def test_callers_marks_are_kept(self):
        self.assertFalse(needs_accentor("к+ошка и собака", "ru", STRESSED))

    def test_other_languages_never(self):
        self.assertFalse(needs_accentor("Мен балалық", "kk", STRESSED))


class ChunkTest(unittest.TestCase):
    def test_module_does_not_import_torch(self):
        # server.py loads models at import time; text.py must stay importable
        # on an image without torch (the gate's image has no torch at all).
        self.assertNotIn("torch", sys.modules)

    def test_max_chars_is_200(self):
        # 200 is the safe margin the task pins; the real Silero limit is a
        # separate unmeasured question and must not leak into this constant.
        self.assertEqual(MAX_CHARS, 200)

    def test_450_chars_no_punctuation_splits_at_word_boundaries(self):
        # Exactly 450 chars, no punctuation: 79 words of 4 chars plus one 55-char
        # word. The long word spans input offsets 195..208, i.e. it straddles
        # offset 200 — a blind fixed-position cut at 200 lands inside it.
        words = ["word"] * 80
        words[39] = "x" * 55
        text = " ".join(words)
        self.assertEqual(len(text), 450)
        # "no punctuation": every char is a word char or a space.
        self.assertFalse(any(not ch.isspace() and not ch.isalnum() for ch in text))

        chunks = chunk(text)
        self.assertTrue(chunks)

        # Every chunk is under the limit.
        for c in chunks:
            self.assertLessEqual(len(c), 200)

        # No chunk ends mid-word: the last token of each chunk is a whole word
        # of the input.
        input_words = set(text.split(" "))
        for c in chunks:
            self.assertIn(c.split(" ")[-1], input_words)

        # Chunks are contiguous pieces of the input separated by exactly one
        # space: every boundary sits on a space of the input, so no chunk ends
        # mid-word. Joining them with a single space reproduces the input.
        pos = 0
        for i, c in enumerate(chunks):
            if i:
                self.assertEqual(text[pos], " ")
                pos += 1
            self.assertEqual(text[pos:pos + len(c)], c)
            pos += len(c)
        self.assertEqual(pos, len(text))
        self.assertEqual(" ".join(chunks), text)


if __name__ == "__main__":
    unittest.main()
