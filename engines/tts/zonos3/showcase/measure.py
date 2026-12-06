"""Time to first audio and real-time factor on CPU, on zonos3-server's own
stream (/v2/generate, float32 PCM, 44.1 kHz). Runs inside the zonos3
container (run.sh pipes it to `docker compose exec`); standard library only.
Our /v1/audio/speech answers a whole WAV, so its first byte is its last: the
stream is where the engine's own first-audio latency shows."""
import json, statistics, sys, time
import urllib.request as u

sys.path.insert(0, "/app")
import voices as vx  # noqa: E402

V = vx.build(vx.scan("/models/voices"))
UP = "http://127.0.0.1:1919"
RUNS = 3
PHRASES = [
    ("en_savannah", "Hello, this is a short test call from our network."),
    ("ru_pavel", "Здравствуйте, это короткий тестовый звонок из нашей сети."),
    ("ru_vera", "Здравствуйте, это короткий тестовый звонок из нашей сети."),
    ("uk_oksana", "Добрий день, це короткий тестовий дзвінок з нашої мережі."),
    ("bg_boyan", "Здравейте, това е кратко тестово обаждане от мрежата."),
    ("ur_wyatt", "ہیلو، یہ ہمارے نیٹ ورک سے ایک مختصر ٹیسٹ کال ہے۔"),
]


def once(voice, text):
    v = V[voice]
    body = {"text": text, "stream": True, "format": "pcm", "seed": 1,
            "language": vx.upstream_code(v.lang),
            "speaker_embedding_id": v.preset.upstream_id,
            "speaker_mode": "reference" if v.native else "embedding"}
    t0 = time.perf_counter()
    r = u.urlopen(u.Request(UP + "/v2/generate", data=json.dumps(body).encode(),
                            headers={"Content-Type": "application/json"}), timeout=600)
    first, n = None, 0
    while True:
        chunk = r.read1(65536)
        if not chunk:
            break
        if first is None:
            first = time.perf_counter() - t0
        n += len(chunk)
    total = time.perf_counter() - t0
    audio = n / 4 / 44100
    return first, total, audio


once("en_savannah", "Warm up.")
print(f"{'voice':12} {'TTFA s':>7} {'total s':>8} {'audio s':>8} {'RTF':>5}   (median of {RUNS})")
for voice, text in PHRASES:
    runs = [once(voice, text) for _ in range(RUNS)]
    f = statistics.median(r[0] for r in runs)
    t = statistics.median(r[1] for r in runs)
    a = statistics.median(r[2] for r in runs)
    print(f"{voice:12} {f:7.2f} {t:8.2f} {a:8.2f} {t / a:5.2f}")
