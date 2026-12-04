"""Request rules for the sound engine, standard library only so check.sh can test them."""

import array
import io
import sys
import wave


class BadAudio(Exception):
    pass


class TooLarge(Exception):
    pass


def max_upload_bytes(env) -> int:
    """SOUND_MAX_UPLOAD_BYTES, default 25 MiB, as the other audio engines. A bad value falls back."""
    try:
        n = int(env.get("SOUND_MAX_UPLOAD_BYTES", ""))
    except ValueError:
        return 25 * 1024 * 1024
    return n if n > 0 else 25 * 1024 * 1024


def threads(env) -> int:
    """SOUND_THREADS, default 1: onnxruntime threads per clip."""
    try:
        n = int(env.get("SOUND_THREADS", ""))
    except ValueError:
        return 1
    return n if n > 0 else 1


MAX_TOP_K = 50


def top_k(raw: str) -> int:
    """The request's top_k: how many classes to answer, best first; default 5,
    1..MAX_TOP_K. Anything else is ValueError, named."""
    if raw.strip() == "":
        return 5
    try:
        n = int(raw)
    except ValueError:
        raise ValueError(f"top_k {raw!r} is not a number")
    if not 1 <= n <= MAX_TOP_K:
        raise ValueError(f"top_k {n}: 1 to {MAX_TOP_K}")
    return n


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
    ch = w.getnchannels()
    raw = w.readframes(w.getnframes())
    pcm = array.array("h")
    pcm.frombytes(raw[: len(raw) - len(raw) % 2])
    if sys.byteorder != "little":
        pcm.byteswap()
    if ch > 1:
        pcm = array.array("h", (sum(pcm[i:i + ch]) // ch for i in range(0, len(pcm) - ch + 1, ch)))
    if not pcm:
        raise BadAudio("no samples")
    return w.getframerate(), pcm


def answer(model: str, found) -> dict:
    """The classes found, best first: [(index, label, score)] as
    {"object": "list", "data": [{"index", "label", "score"}], "model"} —
    Hugging Face's audio-classification items in an OpenAI-style list."""
    return {
        "object": "list",
        "data": [{"index": i, "label": label, "score": round(score, 4)} for i, label, score in found],
        "model": model,
    }
