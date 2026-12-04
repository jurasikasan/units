import os
import threading
import time

import numpy as np
import sherpa_onnx
import voice_rules
from fastapi import FastAPI, File, Form, HTTPException, UploadFile
from fastapi.responses import JSONResponse

# One speaker-embedding model, an ONNX file sherpa-onnx can run: the image
# bakes 3D-Speaker's CAM++; another file mounted at VOICE_ONNX replaces it.
ONNX = os.getenv("VOICE_ONNX", "/models/voice.onnx")
NAME = os.getenv("VOICE_MODEL_NAME", "3dspeaker-campplus-zh-en-16k-common-advanced")
MAX_UPLOAD = voice_rules.max_upload_bytes(os.environ)

print(f"Loading {NAME} from {ONNX} …")
extractor = sherpa_onnx.SpeakerEmbeddingExtractor(sherpa_onnx.SpeakerEmbeddingExtractorConfig(
    model=ONNX, num_threads=voice_rules.threads(os.environ)))
print(f"{NAME} ready, {extractor.dim} dimensions.")
# One embedding at a time: a clip takes tens of milliseconds, and the
# extractor's thread safety is not promised.
lock = threading.Lock()

app = FastAPI(title="Voice embedding")


# def, not async def: CPU work in FastAPI's threadpool, /health keeps answering.
@app.post("/v1/audio/embeddings")
def embeddings(file: UploadFile = File(...), model: str = Form("")):
    """A speaker embedding of the voice in a WAV clip, in OpenAI's
    createEmbedding answer, of length 1. model names this engine and is not
    read: the answer's model is the one that measured."""
    try:
        rate, pcm = voice_rules.read_wav(voice_rules.read_capped(file.file, MAX_UPLOAD))
    except voice_rules.TooLarge as e:
        raise HTTPException(413, str(e))
    except voice_rules.BadAudio as e:
        raise HTTPException(400, str(e))
    samples = np.frombuffer(pcm.tobytes(), dtype=np.int16).astype(np.float32) / 32768.0
    t0 = time.monotonic()
    with lock:
        stream = extractor.create_stream()
        stream.accept_waveform(rate, samples)
        stream.input_finished()
        if not extractor.is_ready(stream):
            raise HTTPException(400, f"{len(samples) / rate:.2f}s of audio is too short to embed")
        vec = extractor.compute(stream)
    print(f"[embed] audio={len(samples) / rate:.2f}s took={(time.monotonic() - t0) * 1000:.0f}ms")
    return JSONResponse(voice_rules.answer(NAME, voice_rules.unit_length(vec)))


@app.get("/health")
def health():
    return {"status": "ok", "model": NAME, "dim": extractor.dim}
