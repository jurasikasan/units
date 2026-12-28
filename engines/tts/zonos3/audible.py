"""Whether a WAV has speech in it, and a synthesis tried again when it has
not (UNIT-269). ZONOS3 now and then answers a phrase with nothing: a clip a
tenth of a second long, or one of the right length and all but zeros. Given on
as a success it is kept by whatever cache stands in front, and the phrase
stays silent on every call. Standard library only, so check.sh can test it."""

import array
import io
import sys
import wave

# Below either, a clip has no speech. The silent ones seen had a peak of 0-24
# (of 32767), whatever their length; the quietest real clip peaked at 2205. The
# length only backs that up, so it stays under the shortest clip with a voice in
# it, he_noa's and he_eitan's "\u05db\u05df?" (yes?), 0.27 s, which 0.3 refused.
MIN_PEAK = 600
MIN_SECONDS = 0.2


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
        if not sayable(text) or (seconds >= MIN_SECONDS and peak >= MIN_PEAK):
            return data
        last = f"{seconds:.2f} s long with a peak of {peak}"
        log(f"TTS | silent, try {n} of {tries}: {last} | text={text[:50]!r}")
    raise Silent(f"no speech in {tries} tries, the last: {last}")
