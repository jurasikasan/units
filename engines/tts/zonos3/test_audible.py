import array
import io
import math
import random
import unittest
import wave

import audible


def clip(seconds, peak, rate=44100, width=2):
    n = int(seconds * rate)
    b = io.BytesIO()
    with wave.open(b, "wb") as w:
        w.setnchannels(1)
        w.setsampwidth(width)
        w.setframerate(rate)
        w.writeframes(array.array("h", [0, peak, 0, -peak] * (n // 4 + 1))[:n].tobytes() if width == 2 else b"\x80" * n)
    return b.getvalue()


def made(sample, seconds, rate=44100):
    b = io.BytesIO()
    with wave.open(b, "wb") as w:
        w.setnchannels(1), w.setsampwidth(2), w.setframerate(rate)
        w.writeframes(array.array("h", [int(sample(i / rate)) for i in range(int(seconds * rate))]).tobytes())
    return b.getvalue()


def rumble(seconds=1.4):
    """Noise through two low passes at some 200 Hz, fading: the shape of what
    was heard for "ничего не слышно." (UNIT-254)."""
    r, y = random.Random(254), [0.0, 0.0]

    def sample(t):
        y[0] += 0.03 * (r.gauss(0, 1) - y[0])
        y[1] += 0.03 * (y[0] - y[1])
        return max(-32000, min(32000, 90000 * y[1] * math.exp(-t)))
    return made(sample, seconds)


def hush(seconds=1.0):
    """A whisper's sound: noise as it is, no pitch, bright."""
    r = random.Random(1)
    return made(lambda t: max(-32000, min(32000, r.gauss(0, 4000))), seconds)


def deep(seconds=1.0):
    """A low voice: 90 Hz and two overtones, dull but with a pitch."""
    return made(lambda t: sum(6000 / h * math.sin(2 * math.pi * 90 * h * t) for h in (1, 2, 3)), seconds)


SPEECH = clip(0.6, 9000)
FULL_LENGTH_SILENCE = clip(2.6, 17)
TOO_SHORT = clip(0.13, 9000)


class Engine:
    """Answers the given clips in turn and counts what it was asked."""

    def __init__(self, *clips):
        self.clips, self.calls = list(clips), 0

    def __call__(self):
        self.calls += 1
        return self.clips[self.calls - 1]


class Synthesise(unittest.TestCase):
    def run_it(self, engine, text="Да?", tries=3):
        self.log = []
        return audible.synthesise(engine, text, tries, self.log.append)

    def test_speech_is_given_at_once(self):
        for text in ("Да?", "Sì?"):
            e = Engine(SPEECH)
            self.assertEqual(self.run_it(e, text), SPEECH)
            self.assertEqual((e.calls, self.log), (1, []))

    def test_a_silent_clip_is_made_again(self):
        for bad in (FULL_LENGTH_SILENCE, TOO_SHORT, clip(0.2, 0), clip(0, 0)):
            e = Engine(bad, SPEECH)
            self.assertEqual(self.run_it(e), SPEECH)
            self.assertEqual((e.calls, len(self.log)), (2, 1))

    def test_silent_to_the_last_try_is_an_error(self):
        for bad in (FULL_LENGTH_SILENCE, TOO_SHORT):
            e = Engine(bad, bad, bad, SPEECH)
            with self.assertRaises(audible.Silent):
                self.run_it(e)
            self.assertEqual(e.calls, 3)

    def test_a_rumble_is_made_again_then_an_error(self):
        bad = rumble()
        self.assertGreater(audible.measure(bad)[1], 5000)  # loud: no silence
        e = Engine(bad, SPEECH)
        self.assertEqual(self.run_it(e, "ничего не слышно."), SPEECH)
        self.assertEqual(e.calls, 2)
        self.assertIn("noise, try 1", self.log[0])
        with self.assertRaisesRegex(audible.Silent, "noise"):
            self.run_it(Engine(bad, bad, bad))

    def test_a_hushed_and_a_deep_voice_pass(self):
        for good in (hush(), deep()):
            e = Engine(good)
            self.assertEqual(self.run_it(e, "Тсс, тише."), good)
            self.assertEqual(e.calls, 1)

    def test_too_little_sound_is_not_called_noise(self):
        self.assertIsNone(audible.noise(rumble(0.3)))

    def test_at_least_one_try(self):
        self.assertEqual(self.run_it(Engine(SPEECH), tries=0), SPEECH)

    def test_a_text_with_nothing_to_say_may_be_silent(self):
        e = Engine(FULL_LENGTH_SILENCE)
        self.assertEqual(self.run_it(e, "…"), FULL_LENGTH_SILENCE)
        self.assertEqual(e.calls, 1)

    def test_a_quarter_of_a_second_with_a_voice_in_it_passes(self):
        word = clip(0.27, 4441)
        e = Engine(word)
        self.assertEqual(self.run_it(e, "\u05db\u05df?"), word)
        self.assertEqual(e.calls, 1)

    def test_a_try_the_engine_gave_up_on_is_made_again(self):
        def engine(fails):
            left = [None] * fails + [SPEECH]

            def once():
                c = left.pop(0)
                if c is None:
                    raise audible.NotMade("500: generation failed")
                return c
            return once
        self.assertEqual(self.run_it(engine(2)), SPEECH)
        self.assertEqual(len(self.log), 2)
        with self.assertRaisesRegex(audible.Silent, "generation failed"):
            self.run_it(engine(3))

    def test_the_engine_failing_is_not_retried(self):
        def broken():
            raise OSError("down")
        with self.assertRaises(OSError):
            self.run_it(broken)


class Measure(unittest.TestCase):
    def test_seconds_and_peak(self):
        self.assertEqual(audible.measure(clip(0.5, 700)), (0.5, 700))
        self.assertEqual(audible.measure(clip(0, 0)), (0.0, 0))

    def test_the_lowest_sample(self):
        b = io.BytesIO()
        with wave.open(b, "wb") as w:
            w.setnchannels(1), w.setsampwidth(2), w.setframerate(8000)
            w.writeframes(b"\x00\x80" * 8000)
        self.assertEqual(audible.measure(b.getvalue()), (1.0, 32768))

    def test_another_width_is_loud(self):
        with self.assertRaises(ValueError):
            audible.measure(clip(1, 0, width=1))


if __name__ == "__main__":
    unittest.main()
