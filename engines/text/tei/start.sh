#!/bin/sh
# Our settings to text-embeddings-router's. It would read its own variables
# too; these are the ones we stand by, and the defaults are the image's.
set -eu

# candle's work is in Rayon and MKL. ONNX Runtime, which the router takes when
# the model has an onnx/model.onnx, sizes itself by the processors the
# container may use and reads none of these: bound it with the container's cpus.
threads=${TEXT_THREADS:-2}
export RAYON_NUM_THREADS="$threads" OMP_NUM_THREADS="$threads" MKL_NUM_THREADS="$threads"

# The answer's model is what made the vector, and the baked model's name is known
# only of the baked model: a mounted one has to be named.
dir=${TEXT_MODEL_DIR:-/model}
known=
[ "$dir" != /model ] || known=paraphrase-multilingual-mpnet-base-v2@4328cf26
name=${TEXT_MODEL_NAME:-$known}
[ -n "$name" ] || { echo "TEXT_MODEL_NAME: name the model at $dir, with its revision" >&2; exit 2; }
# A prefix makes other vectors of the same model, so the name says it.
[ -z "${TEXT_PREFIX:-}" ] || name="$name+$TEXT_PREFIX"

set -- \
    --model-id "$dir" \
    --served-model-name "$name" \
    --auto-truncate false \
    --max-batch-tokens "${TEXT_BATCH_TOKENS:-512}" \
    --max-client-batch-size "${TEXT_MAX_BATCH:-32}" \
    --tokenization-workers 1 \
    --hostname 0.0.0.0 --port 8099
[ -z "${TEXT_PREFIX:-}" ] || set -- "$@" --default-prompt "$TEXT_PREFIX"

# Nothing is fetched at run time: the model is a directory.
export HF_HUB_OFFLINE=1
exec text-embeddings-router "$@"
