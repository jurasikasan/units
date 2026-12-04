import io
import math
import struct
import unittest
import wave

import voice_rules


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
        rate, pcm = voice_rules.read_wav(wav([1, -2, 3], rate=8000))
        self.assertEqual(rate, 8000)
        self.assertEqual(list(pcm), [1, -2, 3])

    def test_stereo_is_averaged(self):
        rate, pcm = voice_rules.read_wav(wav([100, 300, -10, -30], channels=2))
        self.assertEqual(list(pcm), [200, -20])

    def test_not_wav(self):
        with self.assertRaises(voice_rules.BadAudio):
            voice_rules.read_wav(b"ID3 not a wav")

    def test_8bit_is_refused(self):
        with self.assertRaisesRegex(voice_rules.BadAudio, "16-bit"):
            voice_rules.read_wav(wav([0, 0], width=1))

    def test_empty(self):
        with self.assertRaisesRegex(voice_rules.BadAudio, "no samples"):
            voice_rules.read_wav(wav([]))


class Limits(unittest.TestCase):
    def test_upload_default_and_bad(self):
        self.assertEqual(voice_rules.max_upload_bytes({}), 25 * 1024 * 1024)
        self.assertEqual(voice_rules.max_upload_bytes({"VOICE_MAX_UPLOAD_BYTES": "x"}), 25 * 1024 * 1024)
        self.assertEqual(voice_rules.max_upload_bytes({"VOICE_MAX_UPLOAD_BYTES": "10"}), 10)

    def test_read_capped(self):
        self.assertEqual(voice_rules.read_capped(io.BytesIO(b"abc"), 3), b"abc")
        with self.assertRaises(voice_rules.TooLarge):
            voice_rules.read_capped(io.BytesIO(b"abcd"), 3)

    def test_threads(self):
        self.assertEqual(voice_rules.threads({}), 1)
        self.assertEqual(voice_rules.threads({"VOICE_THREADS": "0"}), 1)
        self.assertEqual(voice_rules.threads({"VOICE_THREADS": "4"}), 4)


class Answer(unittest.TestCase):
    def test_unit_length(self):
        v = voice_rules.unit_length([3.0, 4.0])
        self.assertAlmostEqual(math.hypot(*v), 1.0)
        self.assertEqual(voice_rules.unit_length([0.0, 0.0]), [0.0, 0.0])

    def test_openai_shape(self):
        a = voice_rules.answer("m", [0.6, 0.8])
        self.assertEqual(a["object"], "list")
        self.assertEqual(a["model"], "m")
        self.assertEqual(a["data"], [{"object": "embedding", "index": 0, "embedding": [0.6, 0.8]}])


if __name__ == "__main__":
    unittest.main()
