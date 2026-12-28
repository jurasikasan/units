# ZONOS3-Mini on CPU: Zyphra's own C++/ggml server (zonos3-server) on
# localhost, our adapter (server.py) in front of it on :8000.

# Zyphra/ZONOS3-Mini on Hugging Face on 2026-12-06: the weights below and the
# encoders of the encode stage come from the same revision.
ARG HF_REV=2921b8821772b0bd10a04456863d21abf9d2f283

# --- build: zonos3-server from the pinned upstream commit -------------------
# Rust for zyphra-textnorm (a static library cargo builds inside cmake; edition
# 2024, rust-version 1.88), git because cmake applies upstream's ggml patches
# with `git apply`.
FROM rust:1.100.1-bookworm AS build
RUN apt-get update && apt-get install -y --no-install-recommends cmake \
    && rm -rf /var/lib/apt/lists/*
# Pinned 2026-12-06: main of github.com/Zyphra/ZONOS3-Mini on that day (there
# are no release tags). A bump is a deliberate edit: the server and the GGUFs
# below refuse each other across format changes (its README, "Prepare models").
ARG ZONOS3_REV=aaa1a9887046592759f950d60931141ff759a5ed
WORKDIR /src
RUN git init -q . && git remote add origin https://github.com/Zyphra/ZONOS3-Mini.git \
    && git fetch -q --depth 1 origin "$ZONOS3_REV" && git checkout -q FETCH_HEAD \
    && git submodule update -q --init --depth 1 servers/ggml/ggml third_party/zyphra-textnorm
# GGML_NATIVE=OFF: portable x86-64, as upstream's own Linux release — an image
# built here runs on a host whose CPU differs from the builder's. CPU picks the
# instruction set: avx2 (with FMA, F16C, BMI2; any x86 since 2013) or avx, for
# older hosts such as the lab's Sandy Bridge, which dies of SIGILL on avx2.
# zonos3-server links ggml statically and loads no CPU variants at run time,
# so one image cannot carry both.
ARG CPU=avx2
ARG JOBS=8
# Upstream's short-text mode takes texts of two words and no more; up to five
# here, for a phrase that came out silent without it (UNIT-254). Which text is
# made which way first is server.py's to say. The file is compiled in.
RUN python3 -c 'import json;p="model/src/zonos3/registries/short_text.json";d=json.load(open(p));d["max_words"]=5;d["max_ratio"]=[1,1];json.dump(d,open(p,"w"),ensure_ascii=False)'
RUN case "$CPU" in \
      avx2) ISA="" ;; \
      avx)  ISA="-DGGML_AVX2=OFF -DGGML_FMA=OFF -DGGML_F16C=OFF -DGGML_BMI2=OFF" ;; \
      *) echo "CPU must be avx2 or avx, not $CPU" >&2; exit 1 ;; \
    esac \
    && cd servers/ggml \
    && cmake -B build -DCMAKE_BUILD_TYPE=Release -DBUILD_SHARED_LIBS=OFF -DGGML_NATIVE=OFF $ISA \
    && cmake --build build -j"$JOBS" --target zonos3-server \
    && cp "$(find build -name zonos3-server -type f | head -1)" /zonos3-server
# Upstream's licences, its NOTICE and the third-party texts it names, and the
# same for zyphra-textnorm, which is linked into the binary.
RUN mkdir -p /licence/zyphra-textnorm \
    && cp -r LICENSE NOTICE third_party/licenses /licence/ \
    && cp -r third_party/zyphra-textnorm/LICENSE third_party/zyphra-textnorm/NOTICE \
             third_party/zyphra-textnorm/licenses /licence/zyphra-textnorm/

# --- weights: pinned Hugging Face revision ----------------------------------
FROM python:3.11-slim AS weights
RUN apt-get update && apt-get install -y --no-install-recommends wget ca-certificates \
    && rm -rf /var/lib/apt/lists/*
# Zyphra/ZONOS3-Mini on 2026-12-06. README.md there is the model card (licence:
# apache-2.0, the 43 languages); it ships beside the weights as MODEL_CARD.md.
# Only what CPU speech with the default voices needs: the PTQ backbone
# (0.66 GB; the -edit file is the same weights with rows for the pause tokens,
# which the short-text mode needs, UNIT-254), the small decoder (0.45 GB) and the 27 default voices with their
# precomputed codes and embeddings — so neither speaker encoder is loaded.
ARG HF_REV
ARG HF_BASE=https://huggingface.co/Zyphra/ZONOS3-Mini/resolve/${HF_REV}
COPY voices.txt /tmp/voices.txt
RUN mkdir -p /models/voices \
    && wget -q "$HF_BASE/gguf/backbone-ptq-edit.gguf" -O /models/backbone-ptq-edit.gguf \
    && wget -q "$HF_BASE/gguf/zac-keep2.gguf"    -O /models/zac-keep2.gguf \
    && wget -q "$HF_BASE/README.md"              -O /models/MODEL_CARD.md \
    && wget -q "$HF_BASE/gguf/voices/README.md"  -O /models/voices/README.md \
    && while IFS="|" read -r stem ext; do \
         case "$stem" in ""|\#*) continue;; esac; \
         dir=$(dirname "$stem"); mkdir -p "/models/voices/$dir"; \
         url=$(python3 -c 'import sys,urllib.parse;print(urllib.parse.quote(sys.argv[1]))' "$stem"); \
         for f in ".$ext" .codes.npy .embedding.npy; do \
           wget -q "$HF_BASE/gguf/voices/$url$f" -O "/models/voices/$stem$f" || exit 1; \
         done; \
       done < /tmp/voices.txt

# --- encode: codes and embeddings of our voices, outside the serving image ---
# Not built by `docker build .` (the runtime stage does not reach it):
# encode_voices.sh runs it and writes the .npy files into voices/, where they
# are committed. Upstream's own encoder CLIs at the same pinned commit, the
# encoder weights at the same HF revision (~5.5 GB), ffmpeg because the CLIs
# decode every clip through it. The serving image keeps none of it.
FROM build AS encode
RUN apt-get update && apt-get install -y --no-install-recommends ffmpeg \
    && rm -rf /var/lib/apt/lists/*
ARG JOBS=8
RUN cd servers/ggml && cmake --build build -j"$JOBS" --target zac-encoder-cli spk-encoder-cli \
    && cp "$(find build -name zac-encoder-cli -type f | head -1)" \
          "$(find build -name spk-encoder-cli -type f | head -1)" /usr/local/bin/
ARG HF_REV
ARG HF_BASE=https://huggingface.co/Zyphra/ZONOS3-Mini/resolve/${HF_REV}
RUN mkdir -p /enc && for m in spk-encoder zac-encoder ssl-teacher; do \
      wget -q "$HF_BASE/gguf/$m.gguf" -O "/enc/$m.gguf" || exit 1; \
    done
COPY voices /voices
RUN cd /voices && find . -name "*.wav" | sort | while read -r clip; do \
      stem="${clip%.wav}"; echo "encoding $stem"; \
      zac-encoder-cli /enc/zac-encoder.gguf /enc/ssl-teacher.gguf --audio "$clip" "$stem.codes.npy" --cpu \
      && spk-encoder-cli /enc/spk-encoder.gguf --audio "$clip" "$stem.embedding.npy" --cpu || exit 1; \
    done

FROM scratch AS encoded
COPY --from=encode /voices /

# --- runtime ----------------------------------------------------------------
FROM python:3.11-slim
RUN apt-get update && apt-get install -y --no-install-recommends libgomp1 \
    && rm -rf /var/lib/apt/lists/*
# Versions as piper's image (pinned 2026-10-30).
RUN pip install --no-cache-dir fastapi==0.162.0 uvicorn==0.54.0
COPY --from=build /zonos3-server /usr/local/bin/zonos3-server
COPY --from=build /licence /licence
COPY --from=weights /models /models
# Alignment heads of each language, from the pinned source: the other half of
# the short-text mode (voices.heads).
COPY --from=build /src/assets/laci_heads /models/laci_heads
# Our presets (voices.py's OURS and a French one) with their committed codes and embeddings, beside
# upstream's; SOURCES and NOTICE.md say where each clip comes from.
COPY voices/ /models/voices/
ENV ZONOS3_MODELS_DIR=/models PYTHONUNBUFFERED=1
WORKDIR /app
COPY server.py voices.py audible.py ./
EXPOSE 8000
HEALTHCHECK --interval=30s --timeout=5s --start-period=60s --retries=3 \
    CMD python -c "import urllib.request;urllib.request.urlopen('http://localhost:8000/health').read()"
CMD ["uvicorn", "server:app", "--host", "0.0.0.0", "--port", "8000"]
