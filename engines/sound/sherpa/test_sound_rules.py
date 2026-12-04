import io
import math
import struct
import unittest
import wave

import sound_rules


def wav(samples, rate=16000, channels=1, width=2):
    buf = io.BytesIO()
    w = wave.open(buf, "wb")
    w.setnchannels(channels)
    w.setsampwidth(width)
    w.setframerate(rate)
    if width == 2:
        w.writeframes(struct.pack(f"<{len(samples)}h", *samples))
    else:
        w.writeframes(bytes(len(samples) * width))
    w.close()
    return buf.getvalue()


class ReadWav(unittest.TestCase):
    def test_mono(self):
        rate, pcm = sound_rules.read_wav(wav([1, -2, 3], rate=8000))
        self.assertEqual(rate, 8000)
        self.assertEqual(list(pcm), [1, -2, 3])

    def test_stereo_is_averaged(self):
        rate, pcm = sound_rules.read_wav(wav([100, 300, -10, -30], channels=2))
        self.assertEqual(list(pcm), [200, -20])

    def test_not_wav(self):
        with self.assertRaises(sound_rules.BadAudio):
            sound_rules.read_wav(b"ID3 not a wav")

    def test_8bit_is_refused(self):
        with self.assertRaisesRegex(sound_rules.BadAudio, "16-bit"):
            sound_rules.read_wav(wav([0, 0], width=1))

    def test_empty(self):
        with self.assertRaisesRegex(sound_rules.BadAudio, "no samples"):
            sound_rules.read_wav(wav([]))


class Limits(unittest.TestCase):
    def test_upload_default_and_bad(self):
        self.assertEqual(sound_rules.max_upload_bytes({}), 25 * 1024 * 1024)
        self.assertEqual(sound_rules.max_upload_bytes({"SOUND_MAX_UPLOAD_BYTES": "x"}), 25 * 1024 * 1024)
        self.assertEqual(sound_rules.max_upload_bytes({"SOUND_MAX_UPLOAD_BYTES": "10"}), 10)

    def test_read_capped(self):
        self.assertEqual(sound_rules.read_capped(io.BytesIO(b"abc"), 3), b"abc")
        with self.assertRaises(sound_rules.TooLarge):
            sound_rules.read_capped(io.BytesIO(b"abcd"), 3)

    def test_threads(self):
        self.assertEqual(sound_rules.threads({}), 1)
        self.assertEqual(sound_rules.threads({"SOUND_THREADS": "4"}), 4)

    def test_top_k(self):
        self.assertEqual(sound_rules.top_k(""), 5)
        self.assertEqual(sound_rules.top_k("10"), 10)
        for bad in ("0", "51", "x"):
            with self.assertRaises(ValueError):
                sound_rules.top_k(bad)


class Answer(unittest.TestCase):
    def test_shape(self):
        a = sound_rules.answer("m", [(137, "Music", 0.71234), (0, "Speech", 0.2)])
        self.assertEqual(a["model"], "m")
        self.assertEqual(a["data"][0], {"index": 137, "label": "Music", "score": 0.7123})
        self.assertEqual([d["label"] for d in a["data"]], ["Music", "Speech"])


if __name__ == "__main__":
    unittest.main()
