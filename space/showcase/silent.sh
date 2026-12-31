#!/bin/sh
# Bodies talk in words, and no voice is made until somebody listens (UNIT-292).
# Mira has barge_in. It checks:
#   - space pairs the mouths with the ears in words only;
#   - a phrase nobody listens to is heard in words, exact, and lasts as long as
#     the silent voice says it takes, though the real one is slow; the real one
#     is not asked;
#   - cut by Bruno in the middle, what was spoken of it is what its time allowed;
#   - an ear tapped in the middle of a phrase: that one stays silent, the next is
#     in Mira's own voice, waited for by all, its words told as before;
#   - the same tap put again and again pairs nothing anew; one of two listeners
#     gone, the other hears on; both gone, silence again.
set -eu
exec python3 -u - <<'PY'
import io
import json
import socket
import sys
import threading
import time
import urllib.request
import wave
sys.path.insert(0, "/")
from lib import Redis, check, get, send, tool, wait

H, S, ENGINES, SILENT = "http://bodies:8080", "http://space:8080", "http://engines:8000", "http://silent:8000"
START, END = "speechrecog.start-of-input", "speechrecog.recognition-complete"
DELAY = 4  # the real voice's, silent.yaml
r = Redis()


def body(name):
    return get(f"{H}/bodies/{name}")


def heard(who, whom, typ=END):
    return [e["data"] for e in r.entries(f"body_{who}_events")
            if e["ce_type"] == typ and e["data"].get("source") == f"urn:body:{whom}:"]


def say(who, text):
    """The act's answer and how long it took."""
    t0 = time.monotonic()
    out = tool(f"{H}/bodies/{who}/mcp", "speak_aloud", {"text": text})
    return out, time.monotonic() - t0


def saying(who, text):
    got = []
    t = threading.Thread(target=lambda: got.append(say(who, text)))
    t.start()

    def answer():
        t.join()
        return got[0]
    return answer


def calls():
    return get(ENGINES + "/calls")


def aloud(*sentences):
    """How long the silent voice takes over them, one request each as speaking asks."""
    total = 0
    for s in sentences:
        req = urllib.request.Request(SILENT + "/v1/audio/speech", json.dumps({"model": "silent", "voice": "any", "input": s}).encode())
        with wave.open(io.BytesIO(urllib.request.urlopen(req, timeout=5).read())) as w:
            total += w.getnframes() / w.getframerate()
    return total


def tap(name, port, on=True):
    path = f"{H}/bodies/olaf/ear/taps/{name}"
    return send("PUT", path, {"to": f"demo:{port}"})[0] if on else send("DELETE", path)[0]


def sound(port):
    """The payloads that come to port, those with any sound in them counted."""
    s = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
    s.bind(("", port))
    n = {"packets": 0, "sound": 0}

    def read():
        while True:
            p = s.recv(65536)
            n["packets"] += 1
            head = 12 + (4 + 4 * int.from_bytes(p[14:16], "big") if p[0] & 0x10 else 0)
            n["sound"] += any(p[head:])
    threading.Thread(target=read, daemon=True).start()
    return n


def olaf_gets_sound(yes):
    wait(f"Mira's mouth aimed at Olaf's ear {'in sound' if yes else 'in words only'}",
         lambda: bool(body("mira")["mouth"]["targets"]["olaf"]) == yes, seconds=5)


send("PUT", f"{S}/locations/tavern", {"title": "tavern", "sources": []})
for name, spec in {"mira": {"barge_in": True}, "olaf": {}, "bruno": {}}.items():
    code, _ = send("PUT", f"{H}/bodies/{name}", {"senses": ["hearing"], "voice": "tone_plain", "language": "en",
                                                "hearing": {"recognize": []}, **spec})
    check(code == 201, f"body {name} made: {code}")
for name in ("mira", "olaf", "bruno"):
    wait(f"{name}'s ear", lambda: body(name)["ears"][0]["sense"])
    code, _ = send("PUT", f"{S}/occupants/{name}", {"location": "tavern", "body": f"{H}/bodies/{name}"})
    check(code < 300, f"{name} is in the tavern")
mouth = body("mira")["mouth"]
check(mouth["targets"] == {"olaf": "", "bruno": ""} and set(mouth["words"]) == {"olaf", "bruno"}, f"paired in words only: {mouth}")

# --- nobody listens ----------------------------------------------------------
LINE = ["Good evening, Olaf, is it still snowing outside?", "I have been waiting here since noon."]
want = aloud(*LINE)
out, took = say("mira", " ".join(LINE))
check(out["spoken"] == " ".join(LINE) and out["listeners"] == 2, f"Mira has said it: {out}")
check(want - 0.2 < took < want + 1, f"in {took:.2f} s, {want:.2f} aloud")
wait("both to hear it", lambda: all([d["text"] for d in heard(w, "mira")] == [" ".join(LINE)] for w in ("olaf", "bruno")), seconds=5)
print("ok: Olaf and Bruno heard it, word for word")
c = calls()
check(c["speech"] == 0 and c["transcriptions"] == 0 and c["silent"] == 2, f"no voice was made and nothing recognised: {c}")

# --- cut ------------------------------------------------------------------------
STORY = "Once upon a time there was a harbour where nobody ever slept, and every ship that came in was given a name."
answer = saying("mira", STORY)
wait("Olaf to hear her begin", lambda: len(heard("olaf", "mira", START)) == 2, seconds=5)
time.sleep(2.5)
say("bruno", "Fire!")
out, took = answer()
part = len(out["spoken"]) / len(STORY)
check(out["completion_cause"] == "barge-in" and 0 < part < 1 and STORY.startswith(out["spoken"]), f"cut by Bruno: {out}")
check(abs(part - took / aloud(STORY)) < 0.15, f"{part:.0%} of the words in {took / aloud(STORY):.0%} of its time")
wait("Olaf to hear the end", lambda: heard("olaf", "mira")[-1]["text"] == out["spoken"], seconds=5)
print("ok: Olaf heard of it what was spoken")

# --- somebody listens, from the middle of a phrase ---------------------------------
web = sound(5004)
answer = saying("mira", STORY)
wait("Olaf to hear her begin", lambda: len(heard("olaf", "mira", START)) == 3, seconds=5)
check(tap("web", 5004) == 201, "somebody listens to Olaf's ear")
olaf_gets_sound(True)
out, _ = answer()
check(out["spoken"] == STORY and calls()["speech"] == 0 and web["sound"] == 0, f"the phrase under way stays silent, whole: {web}")
paired = get(S + "/health")["counts"]["paired"]
for _ in range(3):
    check(tap("web", 5004) == 200, "the same tap put again")
out, took = say("mira", "Now you can hear me.")
check(calls()["speech"] == 1 and took > DELAY, f"the next is in her own voice, waited for {took:.1f} s: {out}")
check(web["sound"] > 40, f"and the listener has its sound: {web}")
wait("both to hear it in words", lambda: all(heard(w, "mira")[-1]["text"] == "Now you can hear me." for w in ("olaf", "bruno")), seconds=5)
check(get(S + "/health")["counts"]["paired"] == paired, "nothing was paired anew for the tap put again")

# --- a second listener, and the first gone -------------------------------------------
tape = sound(5006)
tap("tape", 5006)
tap("web", 5004, on=False)
time.sleep(1)
say("mira", "Are you still there?")
check(calls()["speech"] == 2 and tape["sound"] > 40, f"a second listener is one too, with the first gone: {tape}")

# --- nobody again -------------------------------------------------------------------
tap("tape", 5006, on=False)
olaf_gets_sound(False)
out, took = say("mira", "And now I speak to myself.")
check(calls()["speech"] == 2 and took < aloud("And now I speak to myself.") + 1, f"nobody listens: silent again, {took:.2f} s")
wait("Olaf to hear it", lambda: heard("olaf", "mira")[-1]["text"] == "And now I speak to myself.", seconds=5)
for who in ("olaf", "bruno"):
    check(len(heard(who, "mira")) == len(heard(who, "mira", START)) == 6, f"{who} heard six phrases, each with one beginning and one end")
check(calls()["transcriptions"] == 0, f"nothing was recognised: {calls()}")
print("PASS")
PY
