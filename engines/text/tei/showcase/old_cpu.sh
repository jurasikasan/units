#!/bin/bash
# The image on an emulated Sandy Bridge (AVX, no AVX2, FMA or F16C) beside the
# same image on the real processor: both answer, and alike. An instruction the
# old one lacks ends the process, as it would there.
#
#   ./old_cpu.sh path/to/qemu-x86_64-static      # Debian's qemu-user-static
set -euo pipefail
cd "$(dirname "$0")"
qemu=$(realpath "${1:?the path of a static qemu-x86_64}")
tag=text-old-cpu-$$
trap 'docker rm -f $tag-real $tag-old >/dev/null 2>&1 || true; docker image rm $tag >/dev/null 2>&1 || true' EXIT

docker build -q -t "$tag" .. >/dev/null
docker run -d --name "$tag-real" -p 127.0.0.1::8099 "$tag" >/dev/null
# The emulator does not follow an exec, so the router is given to it in place
# of itself, by a wrapper earlier in PATH.
docker run -d --name "$tag-old" -p 127.0.0.1::8099 -v "$qemu:/qemu:ro" --entrypoint sh "$tag" -c '
    mkdir /old && printf "#!/bin/sh\nexec /qemu -cpu SandyBridge /usr/local/bin/text-embeddings-router \"\$@\"\n" > /old/text-embeddings-router
    chmod +x /old/text-embeddings-router && PATH=/old:$PATH exec sh /start.sh' >/dev/null

python3 - "$(docker port "$tag-real" 8099)" "$(docker port "$tag-old" 8099)" <<'P'
import json, sys, time, urllib.request as u
T = ["Смотрю на голубей, в руке хлеб.", "I carry the cup away, it is everybody's."]
def ask(at):
    for _ in range(90):
        try:
            u.urlopen(f"http://{at}/health", timeout=5); break
        except OSError:
            time.sleep(1)
    r = u.Request(f"http://{at}/v1/embeddings", json.dumps({"model": "", "input": T}).encode(), {"Content-Type": "application/json"})
    return [d["embedding"] for d in json.load(u.urlopen(r, timeout=120))["data"]]
real, old = (ask(at) for at in sys.argv[1:])
worst = min(sum(x * y for x, y in zip(a, b)) for a, b in zip(real, old))
print(f"Sandy Bridge against this processor: cosine {worst:.6f}")
sys.exit(worst < 0.9999)
P
docker logs "$tag-old" 2>&1 | grep -i "mkl warning" || true
