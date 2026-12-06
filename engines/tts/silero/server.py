"""Silero TTS behind OpenAI's audio API.

    POST /v1/audio/speech {"model","input","voice","response_format"?} → audio/wav
    GET  /v1/audio/voices → {"voices":[{"id","gender","langs":[]}]}  (ours: OpenAI lists none)
    GET  /health

One model, `v5_cis_base_nostress` (MIT, LICENSE_CIS in silero-models); the
voice chosen by the caller decides the language, and with it which letters
the text is cleaned to and whether stress marks are placed. There is no
language auto-detection — guessing produced a different voice than the caller
asked for, which on a live call is worse than an accent.

Stress: the model expects a "+" before the stressed vowel of every word in
Russian, Belarusian and Ukrainian, and none elsewhere. Text for those
languages that carries no "+" is stressed by silero-stress (MIT, weights in
its wheel, no network); text that carries one is the caller's and is spoken
as sent.
"""

import io
import os
import time

import soundfile as sf
import torch
from fastapi import FastAPI, HTTPException
from fastapi.responses import Response
from silero_stress import load_accentor

from text import chunk, clean, has_letters, needs_accentor
from voices import MODEL, STRESSED, build_voices, retired_env
from wavutil import concat_wavs

app = FastAPI(title="Silero TTS")

SAMPLE_RATE = 48000

# A deployment that still names the English speaker expects an English voice
# this engine no longer has; starting anyway would turn that into a 400 on
# every call, far from the cause.
_retired = retired_env(os.environ)
if _retired:
    raise SystemExit(
        f"{', '.join(_retired)} set, but English left this engine with v4/v3 "
        f"(non-commercial models); unset it and pick a voice from /v1/audio/voices "
        f"(README, Voices)."
    )

# The table lives in voices.py so the gate can test it without torch; genders
# stay hand-annotated next to the engine, which reports none.
VOICES = build_voices()

# Pick best available device. torch.xpu only exists in Intel-flavoured builds, so
# probe it via getattr — the same server.py has to run on the CUDA image too.
_xpu = getattr(torch, "xpu", None)
if _xpu is not None and _xpu.is_available():
    DEVICE = "xpu"
elif torch.cuda.is_available():
    DEVICE = "cuda"
else:
    DEVICE = "cpu"


def _load():
    m, _ = torch.hub.load(
        repo_or_dir="snakers4/silero-models",
        model="silero_tts",
        language="ru",  # the package's place in models.yml, not a voice language
        speaker=MODEL,
        verbose=False,
    )
    if DEVICE != "cpu":
        moved = m.to(DEVICE)
        if moved is not None:
            m = moved
    return m


print(f"Loading Silero {MODEL} on {DEVICE} …")
MODEL_OBJ = _load()

# The table is hand-written from the README; the model is the authority. A
# listed voice the model lacks would start healthy and answer 500.
_missing = sorted(set(VOICES) - set(getattr(MODEL_OBJ, "speakers", VOICES)))
if _missing:
    raise SystemExit(f"Silero {MODEL} has no speaker(s) {', '.join(_missing)} (voices.py)")

# The accentors are left where load_accentor puts them, not moved to DEVICE:
# ~0.5 ms a word on one CPU thread (silero-stress README) is not worth a GPU.
ACCENTORS = {}
for _lang, _name in STRESSED.items():
    _acc = load_accentor(lang=_name)
    if _acc is None:  # load_accentor answers an unknown lang with None, not a raise
        raise SystemExit(f"silero-stress has no accentor {_name!r}")
    ACCENTORS[_lang] = _acc
print(f"Silero ready — device: {DEVICE}, {len(VOICES)} voices, "
      f"accentors: {', '.join(ACCENTORS)}")


def _synth_chunk(text: str, speaker: str) -> bytes:
    with torch.inference_mode():
        audio = MODEL_OBJ.apply_tts(text=text, speaker=speaker, sample_rate=SAMPLE_RATE)
    buf = io.BytesIO()
    sf.write(buf, audio.cpu().numpy(), SAMPLE_RATE, format="WAV", subtype="PCM_16")
    buf.seek(0)
    return buf.read()


def synthesize(text: str, voice_id: str) -> bytes:
    lang = VOICES[voice_id]["lang"]
    text = clean(text, lang)
    if not has_letters(text):
        raise ValueError(f"no {lang} letters in the text for voice {voice_id!r}")
    # Whole text, before chunking: the accentor resolves homographs from context.
    if needs_accentor(text, lang, STRESSED):
        text = ACCENTORS[lang](text)
    return concat_wavs([_synth_chunk(c, voice_id) for c in chunk(text)])


# Every voice speaks once before the service is up: a speaker the model
# cannot voice otherwise starts healthy and answers 500 on every request. The
# words are from Silero's own CIS samples, one per language.
_PROBE = {
    "az": "Mən", "hy": "Ես", "ba": "Күп", "be": "Вечарам", "ka": "მე",
    "kbd": "Сэ", "kk": "Мен", "xal": "Би", "ky": "Мен", "mdf": "Монь",
    "ru": "тест", "tg": "Ман", "tt": "Мин", "udm": "Мон", "uz": "Men",
    "uk": "Я", "kjh": "Мин", "cv": "Эпĕ", "myv": "Монь", "sah": "Мин",
}  # english-check: data
for _vid, _v in VOICES.items():
    try:
        synthesize(_PROBE[_v["lang"]], _vid)
    except Exception as e:
        raise SystemExit(f"Silero voice {_vid!r} cannot synthesize: {e}")
print(f"Silero probe ok — {len(VOICES)} voice(s)")


# Deliberately the same shape as the "TTS |" line of the other engines (piper, voxcpm).
# Comparing engines meant reading three log formats, one of which — this one —
# did not exist, so silero's cost was the only one we had to infer from the
# outside. Every number we inferred that way turned out to be wrong.
_WAV_HEADER_BYTES = 44


def _log_timing(voice_id: str, text: str, wav: bytes, gen: float) -> None:
    dur = max(len(wav) - _WAV_HEADER_BYTES, 0) / 2 / SAMPLE_RATE  # 16-bit mono
    rtf = gen / dur if dur else 0.0
    print(f"TTS | voice={voice_id} device={DEVICE} generate={gen:.3f}s "
          f"audio={dur:.2f}s RTF={rtf:.2f} | text={text[:50]!r}")


@app.post("/v1/audio/speech")
async def speech(body: dict):
    """OpenAI's createSpeech. model names this engine and is not read; the only
    response_format is wav, at SAMPLE_RATE (the caller resamples)."""
    fmt = body.get("response_format") or "wav"
    if fmt != "wav":
        raise HTTPException(400, f"response_format {fmt!r}: this engine answers wav only")
    return _speak((body.get("input") or "").strip(), (body.get("voice") or "").strip())


def _speak(text: str, voice_id: str) -> Response:
    if not text:
        raise HTTPException(400, "input is required")
    if not voice_id:
        raise HTTPException(400, "voice is required (see GET /v1/audio/voices)")
    if voice_id not in VOICES:
        raise HTTPException(400, f"unknown voice {voice_id!r} (see GET /v1/audio/voices)")
    t0 = time.perf_counter()
    try:
        audio = synthesize(text, voice_id)
    except ValueError as e:
        raise HTTPException(400, str(e))
    except Exception as e:
        raise HTTPException(500, str(e))
    _log_timing(voice_id, text, audio, time.perf_counter() - t0)
    return Response(content=audio, media_type="audio/wav")


@app.get("/v1/audio/voices")
def voices():
    return {"voices": [
        {"id": vid, "gender": v["gender"], "langs": [v["lang"]]}
        for vid, v in VOICES.items()
    ]}


@app.get("/health")
def health():
    return {"status": "ok", "engine": "silero", "model": MODEL, "device": DEVICE,
            "voices": list(VOICES), "sample_rate": SAMPLE_RATE}
