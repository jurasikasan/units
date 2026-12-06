"""zonos3 on its own: four phrases spoken, each heard back by whisper, and an
undeclared language refused. Exits non-zero on the first broken promise;
what whisper heard is printed for a person to judge, not asserted."""
import io, json, time, wave
import urllib.error, urllib.request as u

TTS = "http://zonos3:8000"
STT = "http://whisper:8001"

# ~6-10 words each: the length route_tester speaks in a call.
PHRASES = [
    ("en", "en_savannah", "Hello, this is a short test call from our network."),
    ("ru", "ru_wyatt", "Здравствуйте, это короткий тестовый звонок из нашей сети."),
    ("bg", "bg_savannah", "Здравейте, това е кратко тестово обаждане от мрежата."),
    ("ur", "ur_wyatt", "ہیلو، یہ ہمارے نیٹ ورک سے ایک مختصر ٹیسٹ کال ہے۔"),
    ("tl", "tl_savannah", "Kumusta, ito ay isang maikling pagsubok na tawag mula sa network."),
]


def check(ok, what):
    if not ok:
        raise SystemExit("FAIL: " + what)
    print("ok:", what, flush=True)


def speak(voice, text):
    req = u.Request(TTS + "/v1/audio/speech", headers={"Content-Type": "application/json"},
                    data=json.dumps({"model": "zonos3", "input": text, "voice": voice}).encode())
    return u.urlopen(req, timeout=600)


def hear(wav, lang):
    b = "showcase"
    body = (f'--{b}\r\nContent-Disposition: form-data; name="language"\r\n\r\n{lang}\r\n'
            f'--{b}\r\nContent-Disposition: form-data; name="file"; filename="a.wav"\r\n'
            f'Content-Type: audio/wav\r\n\r\n').encode() + wav + f"\r\n--{b}--\r\n".encode()
    req = u.Request(STT + "/v1/audio/transcriptions", data=body,
                    headers={"Content-Type": f"multipart/form-data; boundary={b}"})
    return json.load(u.urlopen(req, timeout=600))["text"].strip()


voices = {v["id"]: v for v in json.load(u.urlopen(TTS + "/v1/audio/voices"))["voices"]}
langs = {l for v in voices.values() for l in v["langs"]}
check(len(langs) == 43, f"voices cover the 43 declared languages ({len(voices)} voices)")
check("lv" not in langs and "sw" not in langs, "lv and sw, which the model does not declare, have no voice")

# One warm-up: the first request pays for graph caches the rest reuse.
speak("en_savannah", "Warm up.").read()

for lang, voice, said in PHRASES:
    t0 = time.perf_counter()
    r = speak(voice, said)
    wav = r.read()
    gen = time.perf_counter() - t0
    with wave.open(io.BytesIO(wav)) as w:
        rate, dur = w.getframerate(), w.getnframes() / w.getframerate()
        width = w.getsampwidth()
    check(r.headers.get("Content-Type") == "audio/wav" and rate == 44100 and width == 2,
          f"{voice}: WAV 16-bit at 44.1 kHz")
    check(dur > 1.0, f"{voice}: {dur:.2f} s of audio in {gen:.2f} s (RTF {gen / dur:.2f})")
    print(f"   said:  {said}\n   heard: {hear(wav, lang)}", flush=True)

try:
    speak("lv_wyatt", "Labdien, šis ir īss testa zvans.")
    check(False, "lv_wyatt refused")
except urllib.error.HTTPError as e:
    detail = json.load(e)["detail"]
    check(e.code == 400 and "not one ZONOS3-Mini declares" in detail, f"lv_wyatt refused: {e.code} {detail}")

print("PASS")
