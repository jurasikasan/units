"""zonos3 on its own: phrases spoken, each heard back by whisper, and an
undeclared language refused. Exits non-zero on the first broken promise.

Our native voices, one or more a language (UNIT-192, 211, 225), must be
heard: whisper's transcript has to come close to the text (CLOSE, a character
ratio after lowercasing and dropping punctuation), since a voice that babbles
is the failure they were added to fix. The rest is printed for a person to judge.
Sampling is not seeded, so the words whisper slips on change from run to run."""
import difflib, io, json, re, time, wave
import urllib.error, urllib.request as u

TTS = "http://zonos3:8000"
STT = "http://whisper:8001"

# ~6-10 words each: the length route_tester speaks in a call. The last field
# says whether whisper must hear it (our native voices) or a person judges.
RU = "Здравствуйте, это короткий тестовый звонок из нашей сети."
PHRASES = [
    ("en", "en_savannah", "Hello, this is a short test call from our network.", False),
    ("ru", "ru_pavel", RU, True),
    ("ru", "ru_vera", RU, True),
    ("uk", "uk_oksana", "Добрий день, це короткий тестовий дзвінок з нашої мережі.", True),
    ("bg", "bg_boyan", "Здравейте, това е кратко тестово обаждане от мрежата.", True),
    ("uk", "uk_taras", "Добрий день, це короткий тестовий дзвінок з нашої мережі.", True),
    # route_tester's director lines (UNIT-211), the text these voices exist for.
    ("bg", "bg_rada", "Казвам се Ана и тествам как минават обажданията.", True),
    ("fr", "fr_claire", "Je m'appelle Anna et je teste le passage des appels.", True),
    ("pl", "pl_zofia", "Sprawdzamy, czy numer wyświetla się poprawnie. Nic więcej nie potrzebuję.", True),
    ("nl", "nl_daan", "We controleren of het nummer goed wordt weergegeven. Meer heb ik niet nodig.", True),
    ("nl", "nl_sanne", "Ik ben Anna en ik controleer de telefoonverbinding.", True),
    ("ar", "ar_karim", "نتحقق من أن الرقم يظهر بشكل صحيح. هذا كل ما أحتاجه.", True),
    ("ur", "ur_wyatt", "ہیلو، یہ ہمارے نیٹ ورک سے ایک مختصر ٹیسٹ کال ہے۔", False),
    ("ja", "ja_hana", "もしもし、聞こえますか。電話回線の簡単なテストです。", True),
    ("el", "el_eleni", "Γεια σας, αυτή είναι μια σύντομη δοκιμαστική κλήση.", True),
    ("he", "he_noa", "שלום, זאת שיחת בדיקה קצרה של קו הטלפון.", True),
    ("sv", "sv_astrid", "Hej, det här är ett kort testsamtal från vårt nätverk.", True),
    ("da", "da_freja", "Hej, det her er et kort testopkald fra vores netværk.", True),
    ("cs", "cs_tereza", "Dobrý den, toto je krátký zkušební hovor z naší sítě.", True),
    ("hu", "hu_ilona", "Jó napot, ez egy rövid teszthívás a hálózatunkból.", True),
    ("ro", "ro_ioana", "Bună ziua, acesta este un scurt apel de test din rețeaua noastră.", True),
    ("id", "id_dewi", "Halo, ini panggilan uji coba singkat dari jaringan kami.", True),
    ("tl", "tl_luz", "Kumusta, ito ay isang maikling pagsubok na tawag mula sa network.", True),
]
CLOSE = 0.8


def similar(a, b):
    norm = lambda s: " ".join(re.sub(r"[^\w\s]", " ", s.lower()).split())
    return difflib.SequenceMatcher(None, norm(a), norm(b)).ratio()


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
for vid in ("ru_pavel", "ru_vera", "uk_oksana", "bg_boyan",
            "pl_jan", "pl_zofia", "nl_daan", "nl_sanne", "ar_karim", "ar_layla",
            "bg_rada", "uk_taras", "fr_claire", "ja_hana", "ja_kenji", "el_eleni", "he_noa",
            "he_eitan", "sv_astrid", "sv_nils", "da_freja", "da_mikkel", "cs_tereza", "hu_ilona",
            "ro_ioana", "id_dewi", "tl_luz"):
    v = voices.get(vid, {})
    check(v.get("native") and v.get("gender") and v.get("source") and v.get("licence"),
          f"{vid}: native, {v.get('gender')}, from {v.get('source')} ({v.get('licence')})")
for lang in "ru uk bg pl nl ar ja el he sv da cs hu ro id tl".split():
    check(f"{lang}_wyatt" not in voices, f"{lang} has native voices, no stand-ins")

# One warm-up: the first request pays for graph caches the rest reuse.
speak("en_savannah", "Warm up.").read()

for lang, voice, said, must in PHRASES:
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
    heard = hear(wav, lang)
    print(f"   said:  {said}\n   heard: {heard}", flush=True)
    if must:
        r = similar(said, heard)
        check(r >= CLOSE, f"{voice}: whisper heard the text ({r:.2f} >= {CLOSE})")

# English in a Russian voice (UNIT-246): words, not letters spelled out, in
# about the time an English voice takes. The length is what tells: spelled,
# five words took 9-11 s.
EN = "Sorry, could you tell me what number you see on your screen?"
length = {}
for voice in ("en_savannah", "ru_vera"):
    wav = speak(voice, EN).read()
    with wave.open(io.BytesIO(wav)) as w:
        length[voice] = w.getnframes() / w.getframerate()
    heard = hear(wav, "en")
    print(f"   said:  {EN}\n   heard: {heard}", flush=True)
    r = similar(EN, heard)
    check(r >= CLOSE, f"{voice}: whisper heard the English ({r:.2f} >= {CLOSE}), {length[voice]:.2f} s")
check(length["ru_vera"] <= 1.5 * length["en_savannah"], "ru_vera takes about as long as en_savannah")

# One word alone (UNIT-254): made with a sentence after it and cut before that
# sentence. Alone, "Эх…" was silence seven times of eight. All five takes have
# to come, and none may keep the sentence, which is over two seconds long.
for voice, word in (("ru_vera", "Эх…"), ("he_noa", "ואחרי זה?"), ("he_noa", "אני מבינה אתכם.")):
    took = []
    for _ in range(5):
        with wave.open(io.BytesIO(speak(voice, word).read())) as w:
            took.append(w.getnframes() / w.getframerate())
    check(max(took) < 2.0, f"{voice}: {word!r} spoken 5 times of 5, "
                           f"{min(took):.2f}-{max(took):.2f} s, the word alone")

try:
    speak("lv_wyatt", "Labdien, šis ir īss testa zvans.")
    check(False, "lv_wyatt refused")
except urllib.error.HTTPError as e:
    detail = json.load(e)["detail"]
    check(e.code == 400 and "not one ZONOS3-Mini declares" in detail, f"lv_wyatt refused: {e.code} {detail}")

print("PASS")
