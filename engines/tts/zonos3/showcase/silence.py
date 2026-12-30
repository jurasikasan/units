"""The adapter in front of an engine that goes silent (silent_server.py): a
silent phrase is made again, and one silent to the last try is a 502, not a
200. Run by run.sh inside the `silent` container; no model is asked."""
import array
import io
import json
import urllib.error
import urllib.request as u
import wave


def ask(text):
    req = u.Request("http://127.0.0.1:8000/v1/audio/speech", headers={"Content-Type": "application/json"},
                    data=json.dumps({"model": "zonos3", "input": text, "voice": "ru_vera"}).encode())
    try:
        with u.urlopen(req, timeout=30) as r, wave.open(io.BytesIO(r.read())) as w:
            return r.status, max(array.array("h", w.readframes(w.getnframes())))
    except urllib.error.HTTPError as e:
        return e.code, json.load(e)["detail"]


def check(ok, what):
    if not ok:
        raise SystemExit("FAIL: " + what)
    print("ok:", what, flush=True)


for text, code in (("Да?", 200), ("silent once, Да?", 200), ("noise once, Да?", 200), ("fails once, Да?", 200), ("only alone", 200), ("only with it, three words", 200), ("always silent", 502), ("always short", 502), ("always noise", 502)):
    got, what = ask(text)
    check(got == code and (code != 200 or what > 600) and (code == 200 or "3 tries" in what), f"{text!r}: {got} {what}")
print("SILENCE PASS")
