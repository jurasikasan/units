import os
import threading
import time

import numpy as np
import sherpa_onnx
import sound_rules
from fastapi import FastAPI, File, Form, HTTPException, UploadFile
from fastapi.responses import JSONResponse

# One audio-tagging model sherpa-onnx runs: the image bakes CED-tiny (int8)
# and AudioSet's class names; other files mounted at SOUND_ONNX and
# SOUND_LABELS replace them.
ONNX = os.getenv("SOUND_ONNX", "/models/model.int8.onnx")
LABELS = os.getenv("SOUND_LABELS", "/models/class_labels_indices.csv")
NAME = os.getenv("SOUND_MODEL_NAME", "ced-tiny-audioset")
MAX_UPLOAD = sound_rules.max_upload_bytes(os.environ)

print(f"Loading {NAME} from {ONNX} …")
tagger = sherpa_onnx.AudioTagging(sherpa_onnx.AudioTaggingConfig(
    model=sherpa_onnx.AudioTaggingModelConfig(ced=ONNX, num_threads=sound_rules.threads(os.environ)),
    labels=LABELS, top_k=sound_rules.MAX_TOP_K))
print(f"{NAME} ready.")
# One clip at a time: a 2 s clip takes a few milliseconds, and the tagger's
# thread safety is not promised.
lock = threading.Lock()

app = FastAPI(title="Sound classes")


# def, not async def: CPU work in FastAPI's threadpool, /health keeps answering.
@app.post("/v1/audio/classifications")
def classifications(file: UploadFile = File(...), model: str = Form(""), top_k: str = Form("")):
    """The sound classes heard in a WAV clip, best first, each with its score
    (0..1, each class on its own: a clip may be speech and music both).
    model names this engine and is not read."""
    try:
        k = sound_rules.top_k(top_k)
        rate, pcm = sound_rules.read_wav(sound_rules.read_capped(file.file, MAX_UPLOAD))
    except sound_rules.TooLarge as e:
        raise HTTPException(413, str(e))
    except (sound_rules.BadAudio, ValueError) as e:
        raise HTTPException(400, str(e))
    samples = np.frombuffer(pcm.tobytes(), dtype=np.int16).astype(np.float32) / 32768.0
    t0 = time.monotonic()
    with lock:
        stream = tagger.create_stream()
        stream.accept_waveform(rate, samples)
        events = tagger.compute(stream)
    found = [(e.index, e.name, float(e.prob)) for e in events[:k]]
    print(f"[classify] audio={len(samples) / rate:.2f}s took={(time.monotonic() - t0) * 1000:.0f}ms "
          f"top={found[0][1] if found else '-'}")
    return JSONResponse(sound_rules.answer(NAME, found))


@app.get("/health")
def health():
    return {"status": "ok", "model": NAME}
