"""ZONOS3-Mini behind OpenAI's audio API, the same contract as piper and silero.

    POST /v1/audio/speech {"model","input","voice","response_format"?} → audio/wav
    GET  /v1/audio/voices → {"voices":[{"id","gender","langs":[],"native","source","licence"}]}
    GET  /health → {"status","engine","voices","upstream"}

Zyphra's own C++/ggml server (zonos3-server) does the speaking, on
127.0.0.1:1919 inside the container; this file starts it, waits for it, and is
the only thing exposed. Upstream already answers an OpenAI-shaped
/v1/audio/speech, but not the contract the engines share: its voice is a
`default_<sha1>` id, it has no voice list with languages, its default output
is float32 PCM, and it reads every text as US English unless told otherwise.
Here the voice id names the language (voices.py; English in a voice of a
language not written in Latin is told by its letters), a language the model does
not declare is a 400 rather than a guess, and the answer is always WAV, 16-bit
mono at 44.1 kHz, the model's own rate (the caller resamples). An answer with no
speech in it is made again, and after the last try is a 502 (audible.py).
"""

import io
import itertools
import json
import os
import subprocess
import sys
import threading
import time
import urllib.error
import urllib.request
import wave
from contextlib import asynccontextmanager

from fastapi import FastAPI, HTTPException
from fastapi.responses import Response

import audible
import voices as vx

MODELS = os.getenv("ZONOS3_MODELS_DIR", "/models")
UPSTREAM = os.getenv("ZONOS3_UPSTREAM", "http://127.0.0.1:1919")
SERVER_BIN = os.getenv("ZONOS3_SERVER_BIN", "zonos3-server")
# How long the first load may take (two GGUFs, ~1.1 GB, plus graph warm-up).
START_TIMEOUT = float(os.getenv("ZONOS3_START_TIMEOUT", "300"))
# Upstream's checkpoint default is "reference" (the clip's codes prefixed to the
# prompt). A stand-in reading another language takes "embedding": a prefix of
# English speech primes English, one 192-d row of who is speaking does not.
NATIVE_MODE = os.getenv("ZONOS3_NATIVE_MODE", "reference")
STAND_IN_MODE = os.getenv("ZONOS3_STAND_IN_MODE", "embedding")
# How many times a phrase is made before its silence is an error (UNIT-269).
TRIES = int(os.getenv("ZONOS3_TRIES", "3"))

PRESETS = vx.scan(os.path.join(MODELS, "voices"))
VOICES = vx.build(PRESETS)
HEADS = vx.heads(os.path.join(MODELS, "laci_heads"), {v.lang for v in VOICES.values()} | {"en"})
_proc = None


def _upstream_cmd():
    return [SERVER_BIN, os.path.join(MODELS, "backbone-ptq-edit.gguf"),
            "--cpu", "--host", "127.0.0.1", "--port", UPSTREAM.rsplit(":", 1)[1],
            "--tts-default-voices-dir", os.path.join(MODELS, "voices"),
            *(a for code, path in HEADS.items() for a in ("--laci-heads", f"{code}={path}"))]


def _get(path, timeout=5):
    with urllib.request.urlopen(UPSTREAM + path, timeout=timeout) as r:
        return json.load(r)


def _start_upstream():
    global _proc
    _proc = subprocess.Popen(_upstream_cmd(), stdout=sys.stdout, stderr=sys.stderr)
    deadline = time.monotonic() + START_TIMEOUT
    while time.monotonic() < deadline:
        if _proc.poll() is not None:
            raise RuntimeError(f"zonos3-server exited with {_proc.returncode} while starting")
        try:
            _get("/v2/health", timeout=2)
            break
        except (urllib.error.URLError, OSError, ValueError):
            time.sleep(0.5)
    else:
        raise RuntimeError(f"zonos3-server not up after {START_TIMEOUT:.0f}s")
    # Every preset we list must be one upstream serves, under the id we
    # computed for it: otherwise the first speak would be its 400.
    served = {s["id"] for s in _get("/v2/speakers")["speakers"]}
    missing = sorted(p.name for p in PRESETS.values() if p.upstream_id not in served)
    if missing:
        raise RuntimeError(f"zonos3-server does not serve presets {missing}")
    # Without pause tokens in the model file, or heads, upstream makes one-word
    # texts alone and says nothing of it: they come out as silence (UNIT-254).
    caps = _get("/v2/capabilities")
    headless = sorted(set(HEADS) - set(caps.get("laci_languages") or []))
    if not caps.get("pause_tokens") or headless:
        raise RuntimeError("zonos3-server's short-text mode is off: pause tokens "
                           f"{caps.get('pause_tokens')}, no heads for {headless}")
    print(f"zonos3 ready: {len(PRESETS)} presets, {len(VOICES)} voices in "
          f"{len({v.lang for v in VOICES.values()})} languages")


def _watch():
    # zonos3-server dying under us must take the container down with it,
    # not leave an adapter answering 502 forever behind a green /health.
    code = _proc.wait()
    print(f"zonos3-server exited with {code}; stopping", flush=True)
    os._exit(1)


@asynccontextmanager
async def lifespan(_app):
    _start_upstream()
    threading.Thread(target=_watch, daemon=True).start()
    yield
    if _proc and _proc.poll() is None:
        _proc.terminate()


app = FastAPI(title="ZONOS3-Mini TTS", lifespan=lifespan)


@app.post("/v1/audio/speech")
def speech(body: dict):
    """OpenAI's createSpeech. model names this engine and is not read; the only
    response_format is wav. OpenAI's speed is not offered: upstream refuses it."""
    fmt = body.get("response_format") or "wav"
    if fmt != "wav":
        raise HTTPException(400, f"response_format {fmt!r}: this engine answers wav only")
    text = (body.get("input") or "").strip()
    voice_id = (body.get("voice") or "").strip()
    if not text:
        raise HTTPException(400, "input is required")
    if not voice_id:
        raise HTTPException(400, "voice is required (see GET /v1/audio/voices)")
    voice, err = vx.resolve(VOICES, voice_id)
    if voice is None:
        raise HTTPException(400, err)

    language, with_codes = vx.reading(voice, text)
    req = {"model": "zonos3", "input": text, "voice": voice.preset.upstream_id,
           "response_format": "wav", "language": language,
           "speaker_mode": NATIVE_MODE if with_codes else STAND_IN_MODE}

    # Upstream's short-text mode saves most words of one or two ("Эх…"), and a
    # few come out silent only with it ("是？" of zh_meilin): a phrase that was
    # not made is tried the other way next (UNIT-254).
    modes = itertools.cycle(("auto", "off"))

    def once():
        req["short_text"] = next(modes)
        try:
            with urllib.request.urlopen(urllib.request.Request(
                    UPSTREAM + "/v1/audio/speech", data=json.dumps(req).encode(),
                    headers={"Content-Type": "application/json"}), timeout=300) as r:
                return r.read()
        except urllib.error.HTTPError as e:
            # Its "generation failed": seen on one-word texts, gone on the next try.
            if e.code == 500:
                raise audible.NotMade(f"500: {e.read().decode('utf-8', 'replace')[:200]}")
            raise

    t0 = time.perf_counter()
    try:
        data = audible.synthesise(once, text, TRIES)
    except audible.Silent as e:
        raise HTTPException(502, f"zonos3-server: {e}")
    except urllib.error.HTTPError as e:
        detail = e.read().decode("utf-8", "replace")[:500]
        raise HTTPException(502 if e.code >= 500 else 400, f"zonos3-server {e.code}: {detail}")
    except (urllib.error.URLError, OSError) as e:
        raise HTTPException(502, f"zonos3-server: {e}")
    gen = time.perf_counter() - t0

    with wave.open(io.BytesIO(data)) as w:
        rate, frames = w.getframerate(), w.getnframes()
    dur = frames / rate if rate else 0.0
    # The same "TTS |" line as the other engines, so they compare without
    # reading four log formats.
    print(f"TTS | voice={voice_id} language={language} generate={gen:.3f}s audio={dur:.2f}s "
          f"RTF={gen / dur if dur else 0.0:.2f} | text={text[:50]!r}")
    return Response(content=data, media_type="audio/wav")


@app.get("/v1/audio/voices")
def list_voices():
    return {"voices": [
        {"id": v.id, "gender": v.gender, "langs": [v.lang], "native": v.native,
         "source": v.source, "licence": v.licence}
        for v in sorted(VOICES.values(), key=lambda v: v.id)
    ]}


@app.get("/health")
def health():
    up = _proc is not None and _proc.poll() is None
    return {"status": "ok" if up else "down", "engine": "zonos3",
            "voices": len(VOICES), "upstream": "up" if up else "down"}
