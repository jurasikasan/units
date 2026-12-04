"""Request rules for the voice engine, standard library only so check.sh can test them."""

import array
import io
import math
import sys
import wave


class BadAudio(Exception):
    pass


class TooLarge(Exception):
    pass


def max_upload_bytes(env) -> int:
    """VOICE_MAX_UPLOAD_BYTES, default 25 MiB, as the STT engine takes: a clip
    one ear accepts is never refused by the other. A bad value falls back."""
    raw = env.get("VOICE_MAX_UPLOAD_BYTES", "")
    try:
        n = int(raw)
    except ValueError:
        return 25 * 1024 * 1024
    return n if n > 0 else 25 * 1024 * 1024


def threads(env) -> int:
    """VOICE_THREADS, default 1: onnxruntime threads per embedding."""
    try:
        n = int(env.get("VOICE_THREADS", ""))
    except ValueError:
        return 1
    return n if n > 0 else 1


def read_capped(fileobj, limit: int) -> bytes:
    """Reads at most limit bytes; one byte more means the upload is over the limit."""
    data = fileobj.read(limit + 1)
    if len(data) > limit:
        raise TooLarge(f"upload exceeds {limit} bytes")
    return data


def read_wav(data: bytes):
    """A 16-bit PCM WAV, any rate, mono or several channels (averaged), as
    (rate, samples): an array of int16. Anything else is BadAudio, named."""
    try:
        w = wave.open(io.BytesIO(data))
    except (wave.Error, EOFError) as e:
        raise BadAudio(f"not a WAV file: {e}")
    if w.getsampwidth() != 2:
        raise BadAudio(f"{8 * w.getsampwidth()}-bit samples: 16-bit PCM only")
    rate, ch = w.getframerate(), w.getnchannels()
    raw = w.readframes(w.getnframes())
    pcm = array.array("h")
    pcm.frombytes(raw[: len(raw) - len(raw) % 2])
    if sys.byteorder != "little":
        pcm.byteswap()
    if ch > 1:
        pcm = array.array("h", (sum(pcm[i:i + ch]) // ch for i in range(0, len(pcm) - ch + 1, ch)))
    if not pcm:
        raise BadAudio("no samples")
    return rate, pcm


def unit_length(vec):
    """vec scaled to length 1, so the cosine of two is their dot product; a
    zero vector stays zero."""
    n = math.sqrt(sum(x * x for x in vec))
    if n == 0:
        return [0.0 for _ in vec]
    return [x / n for x in vec]


def answer(model: str, vec) -> dict:
    """OpenAI's createEmbedding answer, one embedding; usage counts no tokens,
    since a clip has none."""
    return {
        "object": "list",
        "data": [{"object": "embedding", "index": 0, "embedding": [round(x, 6) for x in vec]}],
        "model": model,
        "usage": {"prompt_tokens": 0, "total_tokens": 0},
    }
