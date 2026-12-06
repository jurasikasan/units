#!/bin/sh
# Make each clip's .codes.npy and .embedding.npy under voices/ with upstream's
# own encoders, at the pins of the Dockerfile, and write them back beside the
# clips (where they are committed). Run after adding or changing a clip; the
# serving image only copies the results. Heavy: ~5.5 GB of encoder weights on
# the first run (then in the build cache), ~40 s per clip on CPU.
#
#   ./encode_voices.sh            # CPU=avx on a host without AVX2
set -eu
cd "$(dirname "$0")"
out=$(mktemp -d)
trap 'rm -rf "$out"' EXIT
docker build --target encoded --build-arg CPU="${CPU:-avx2}" --output "type=local,dest=$out" .
find "$out" -name "*.npy" | while read -r f; do
  rel=${f#"$out"/}
  cp "$f" "voices/$rel"
  echo "voices/$rel"
done
