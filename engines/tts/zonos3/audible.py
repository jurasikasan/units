"""Whether a WAV has speech in it, and a synthesis tried again when it has
not (UNIT-269). ZONOS3 now and then answers a phrase with nothing: a clip a
tenth of a second long, or one of the right length and all but zeros. Given on
as a success it is kept by whatever cache stands in front, and the phrase
stays silent on every call. Once it answered with a loud rumble instead
(UNIT-254), kept and served the same way. Standard library only, so check.sh
can test it."""

import array
import io
import sys
import wave
from operator import mul

# Below either, a clip has no speech. The silent ones seen had a peak of 0-24
# (of 32767), whatever their length; the quietest real clip peaked at 2205. The
# length only backs that up, so it stays under the shortest clip with a voice in
# it, he_noa's and he_eitan's "\u05db\u05df?" (yes?), 0.27 s, which 0.3 refused.
MIN_PEAK = 600
MIN_SECONDS = 0.2

# The rumble: loud, no pitch in it, and dull. Both are asked for. A whispered
# or hushed word has no pitch either ("Shh, hush." 0.00-0.18 of its frames) but
# is bright, a deep voice is dull but has pitch. The rumble heard on 2026-12-23
# measured 0.12 and 0.018; of 109 short clips in every native voice those under
# 0.5 with a pitch had a brightness of 0.6 and more, and the dullest clip
# (0.054) had a pitch all through.
MAX_NOISE_VOICED = 0.35
MAX_NOISE_BRIGHTNESS = 0.15
MIN_NOISE_FRAMES = 8  # 0.4 s of sound: fewer say too little to refuse a word


class Silent(Exception):
    """Every try came out without speech."""


class NotMade(Exception):
    """The engine itself gave up on this try; the next may well be made."""


def measure(data: bytes):
    """(seconds, peak) of a 16-bit WAV."""
    with wave.open(io.BytesIO(data)) as w:
        if w.getsampwidth() != 2:
            raise ValueError(f"{8 * w.getsampwidth()}-bit WAV, 16-bit expected")
        rate, frames, pcm = w.getframerate(), w.getnframes(), w.readframes(w.getnframes())
    a = array.array("h", pcm)
    if sys.byteorder == "big":
        a.byteswap()
    # Not abs() of each: -32768 has no positive, and two passes in C are faster.
    peak = max(max(a), -min(a)) if a else 0
    return (frames / rate if rate else 0.0), peak


def timbre(data: bytes):
    """(voiced, brightness, frames) of a 16-bit mono WAV: the share of its loud
    50 ms frames that have a pitch (70-400 Hz), how much of it is high rather
    than low, and how many such frames there are. At about 4 kHz, enough for
    both, some 6 ms for a second of audio."""
    with wave.open(io.BytesIO(data)) as w:
        rate, pcm = w.getframerate(), w.readframes(w.getnframes())
    a = array.array("h", pcm)
    if sys.byteorder == "big":
        a.byteswap()
    k = max(1, round(rate / 4000))
    x = [sum(a[i:i + k]) / k for i in range(0, len(a) - k + 1, k)]
    n, low, high = int(rate / k * 0.05), int(rate / k / 400), int(rate / k / 70)
    frames = []
    for i in range(0, len(x) - n - high, n):
        f = x[i:i + n + high]
        mean = sum(f) / len(f)
        f = [v - mean for v in f]
        frames.append((sum(map(mul, f[:n], f[:n])), f))
    top = max((e for e, _ in frames), default=0)
    loud = [(e, f) for e, f in frames if e > top * 0.01]
    if not loud:
        return 1.0, 1.0, 0
    voiced, energy, steps = 0, 0.0, 0.0
    for e, f in loud:
        head = f[:n]
        for lag in range(low, high):
            g = f[lag:lag + n]
            if sum(map(mul, head, g)) > 0.6 * (e * sum(map(mul, g, g))) ** 0.5:
                voiced += 1
                break
        d = [p - q for p, q in zip(f[1:n], f)]
        energy += e
        steps += sum(map(mul, d, d))
    return voiced / len(loud), steps / energy, len(loud)


def noise(data: bytes):
    """What says the clip is a rumble and not speech, or None."""
    voiced, brightness, frames = timbre(data)
    if frames >= MIN_NOISE_FRAMES and voiced < MAX_NOISE_VOICED and brightness < MAX_NOISE_BRIGHTNESS:
        return f"noise: a pitch in {voiced:.0%} of it, brightness {brightness:.3f}"
    return None


def sayable(text: str) -> bool:
    """Whether text has anything to say: "..." may well come out silent."""
    return any(c.isalnum() for c in text)


def synthesise(once, text: str, tries: int, log=print) -> bytes:
    """once() until its WAV has speech, at most `tries` times, then Silent.
    Sampling upstream is not seeded, so the same request asked again is another
    try, and so is a NotMade. Any other failure of once() goes straight to the
    caller."""
    tries = max(1, tries)
    for n in range(1, tries + 1):
        try:
            data = once()
        except NotMade as e:
            last = str(e)
            log(f"TTS | not made, try {n} of {tries}: {last} | text={text[:50]!r}")
            continue
        seconds, peak = measure(data)
        audible = seconds >= MIN_SECONDS and peak >= MIN_PEAK
        rumble = noise(data) if audible else None
        if rumble is None and (audible or not sayable(text)):
            return data
        last = rumble or f"{seconds:.2f} s long with a peak of {peak}"
        log(f"TTS | {'noise' if rumble else 'silent'}, try {n} of {tries}: {last} | text={text[:50]!r}")
    raise Silent(f"no speech in {tries} tries, the last: {last}")
