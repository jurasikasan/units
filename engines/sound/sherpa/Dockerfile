# syntax=docker/dockerfile:1
FROM python:3.12-slim

ENV PIP_DEFAULT_TIMEOUT=120 PIP_RETRIES=5 PYTHONUNBUFFERED=1
COPY requirements.txt /tmp/
RUN --mount=type=cache,target=/root/.cache/pip pip install -r /tmp/requirements.txt

# CED-tiny (Xiaomi, github.com/RicherMans/CED, Apache-2.0), an AudioSet tagger
# of 527 classes, as sherpa-onnx exports it; the class names are AudioSet's
# ontology (Google, CC BY-SA 4.0). Baked in, int8 only, so a cold container
# needs no network.
ADD --checksum=sha256:84baf315b57d61aa69480c4fee878dab54cbc7be3e877db334e65d8b087e23c3 \
    https://github.com/k2-fsa/sherpa-onnx/releases/download/audio-tagging-models/sherpa-onnx-ced-tiny-audio-tagging-2024-04-19.tar.bz2 \
    /tmp/ced.tar.bz2
RUN python3 -c "import tarfile; d='sherpa-onnx-ced-tiny-audio-tagging-2024-04-19/'; t=tarfile.open('/tmp/ced.tar.bz2'); \
[t.extract(d + f, '/tmp', filter='data') for f in ('model.int8.onnx', 'class_labels_indices.csv')]" \
 && mkdir -p /models && mv /tmp/sherpa-onnx-ced-tiny-audio-tagging-2024-04-19/* /models/ && rm -rf /tmp/ced.tar.bz2 /tmp/sherpa-onnx-*

WORKDIR /app
COPY server.py sound_rules.py .

EXPOSE 8098
CMD ["uvicorn", "server:app", "--host", "0.0.0.0", "--port", "8098"]
