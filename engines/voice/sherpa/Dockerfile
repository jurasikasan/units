# syntax=docker/dockerfile:1
FROM python:3.12-slim

ENV PIP_DEFAULT_TIMEOUT=120 PIP_RETRIES=5 PYTHONUNBUFFERED=1
COPY requirements.txt /tmp/
RUN --mount=type=cache,target=/root/.cache/pip pip install -r /tmp/requirements.txt

# 3D-Speaker's CAM++, trained on a large Chinese and English set, 16 kHz, 192
# dimensions; Apache-2.0 (modelscope iic/speech_campplus_sv_zh_en_16k-common_advanced),
# as sherpa-onnx exports it. Baked in, so a cold container needs no network.
ADD --checksum=sha256:53cab20ba8f2eb2f6e2d89ecc18e88ef3222169b61b4419cbc13666744a4574b \
    https://github.com/k2-fsa/sherpa-onnx/releases/download/speaker-recongition-models/3dspeaker_speech_campplus_sv_zh_en_16k-common_advanced.onnx \
    /models/voice.onnx

WORKDIR /app
COPY server.py voice_rules.py .

EXPOSE 8097
CMD ["uvicorn", "server:app", "--host", "0.0.0.0", "--port", "8097"]
