"""Quiet voice probe (UNIT-194): does speech's onset fire on a quiet telephone voice?

Replays a speech recording through what hearing does before the detector, with
Silero VAD in process instead of engines/vad/silero (same model, same 512-sample
windows), and applies speech's onset and merge rule to the answers:

    recording -> 8 kHz -> telephone band (300-3400 Hz) -> level -> G.711 u-law
              -> hearing's 8->16 kHz upsampler (the mean of two neighbours)
              -> 32 ms windows -> silero prob >= 0.5 -> onset 200 ms, merge 400 ms

and prints, per case, how many windows silero calls speech and how many
start-of-input and short bursts speech would report. A prefix is sound the same
session heard before the voice (silero carries its state over), the case
UNIT-194 found: after a sustained louder sound, a low male voice at -30..-45 dBFS
gets no start-of-input at all.

Runs on a laptop CPU, no containers:

    pip install silero-vad==6.2.3 numpy scipy soundfile   # torch from your env
    python3 quiet_voice.py ../../../../engines/tts/zonos3/voices/Russian/Pavel_ru_M_1.wav

`--agc` adds a slow level normaliser in front of the detector (a candidate fix,
not what hearing does) to compare. Nothing here is hearing's code: it is a model
of it, kept next to the showcase for the next time the question comes up.
"""
import argparse

import numpy as np
import soundfile as sf
import torch
from scipy.signal import butter, resample_poly, sosfilt
from silero_vad import load_silero_vad

WIN = 512  # 32 ms at 16 kHz, hearing's window
SEC = WIN / 16000


def ulaw(x):
    """u-law at 8 bits there and back (the continuous law, close to G.711's segments)."""
    x = np.clip(x, -32768, 32767).astype(np.float64) / 32768.0
    y = np.sign(x) * np.log1p(255 * np.abs(x)) / np.log1p(255)
    q = np.round(y * 127) / 127  # 8 bits: sign and 7 of magnitude
    return (np.sign(q) * np.expm1(np.abs(q) * np.log1p(255)) / 255 * 32768).astype(np.int32)


def upsample(x8):
    """internal/resample: every 8 kHz sample, then the mean of it and the next."""
    out = np.empty(2 * len(x8) - 1, np.int32)
    out[0::2] = x8
    out[1::2] = (x8[:-1] + x8[1:]) // 2
    return np.clip(out, -32768, 32767).astype(np.int16)


def db(v):
    return 32768 * 10 ** (v / 20)


def probs(model, x16, agc=False):
    model.reset_states()
    env, out = None, []
    for i in range(0, len(x16) - WIN + 1, WIN):
        w = x16[i:i + WIN].astype(np.float32)
        if agc:  # instant attack, 6 dB/s release, to -20 dBFS, at most +30 dB
            rms = float(np.sqrt((w ** 2).mean())) + 1e-6
            env = rms if env is None or rms > env else max(rms, env * 10 ** (-6 / 20 * SEC))
            w = np.clip(w * min(10 ** 1.5, db(-20) / env), -32768, 32767)
        out.append(float(model(torch.from_numpy(w / 32768.0), 16000)))
    return np.array(out)


def speech_rule(p, onset=0.2, merge=0.4):
    """hearing.go processWindow: (start-of-input, bursts under the onset)."""
    starts = shorts = 0
    cand = None
    for i, sp in enumerate(p >= 0.5):
        ws, we = i * SEC, (i + 1) * SEC
        if cand and ws >= cand[1] + merge:
            shorts += not cand[2]
            cand = None
        if sp:
            cand = [ws, we, False] if cand is None else [cand[0], we, cand[2]]
            if not cand[2] and we >= cand[0] + onset:
                cand[2] = True
                starts += 1
    return starts, shorts


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("wav")
    ap.add_argument("--levels", default="-20,-30,-35,-40,-45", help="dBFS of the voice's loud windows (90th percentile)")
    ap.add_argument("--repeat", type=int, default=4, help="times the recording is said back to back")
    ap.add_argument("--agc", action="store_true")
    a = ap.parse_args()

    d, rate = sf.read(a.wav)
    d = d if d.ndim == 1 else d[:, 0]
    x8 = sosfilt(butter(4, [300, 3400], btype="band", fs=8000, output="sos"), resample_poly(d, 8000, rate))
    w = (x8 * 32767)[: len(x8) // 256 * 256].reshape(-1, 256)
    loud = np.percentile(20 * np.log10(np.sqrt((w ** 2).mean(1)) / 32768 + 1e-9), 90)

    rng = np.random.default_rng(1)
    t = np.arange(8000 * 30) / 8000
    prefixes = {
        "none": np.zeros(0),
        "30s silence": rng.normal(0, db(-70), len(t)),
        "30s 1kHz -10": db(-10) * np.sin(2 * np.pi * 1000 * t),
        "30s noise -30": rng.normal(0, db(-30), len(t)),
    }
    model = load_silero_vad()
    for level in (float(v) for v in a.levels.split(",")):
        voice = x8 * 32767 * 10 ** ((level - loud) / 20)
        for name, pre in prefixes.items():
            x16 = upsample(ulaw(np.concatenate([pre] + [voice] * a.repeat + [np.zeros(8000)])))
            p = probs(model, x16, a.agc)[len(pre) * 2 // WIN:]
            starts, shorts = speech_rule(p)
            print(f"voice {level:5.0f} dBFS after {name:13s}: windows >= 0.5 {int((p >= .5).sum()):4d}/{len(p)}"
                  f"  max {p.max():.2f}  start-of-input {starts}  short {shorts}")


if __name__ == "__main__":
    main()
