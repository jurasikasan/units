#!/bin/sh
# Bodies talk by words beside the sound (UNIT-291). Mira and Olaf have
# barge_in; Bruno talks on whatever he hears. Their ears are opened with
# nothing to recognise in the sound. It checks:
#   - space pairs each mouth with the others' ears in sound and in words;
#   - Olaf hears that Mira began as she begins, and her words, exact, when
#     she has said them, with a beginning and an end; a tap on his ear gets
#     her sound; no transcription was asked for;
#   - while Mira speaks, Olaf does not begin; Bruno, who does, cuts her in the
#     middle: she and all who hear her have only what was spoken. The same
#     the other way round;
#   - Olaf's ear closed: he hears nothing, nor does the tap, and Bruno does;
#   - Bruno, gone to the square in the middle of a phrase, heard a voice and no
#     words, and back before its end is told none of it; the next he hears;
#   - every start had one end, and nobody heard a phrase twice;
#   - Clara, whose ear was left as it was, hears by the sound too: she hears a
#     phrase twice and the transcription is asked for. What not to do.
set -eu
exec python3 -u - <<'PY'
import socket
import sys
import threading
import time
from datetime import datetime
sys.path.insert(0, "/")
from lib import Redis, check, get, send, tool, wait

H, S, ENGINES = "http://bodies:8080", "http://space:8080", "http://engines:8000"
START, END = "speechrecog.start-of-input", "speechrecog.recognition-complete"
r = Redis()


def body(name):
    return get(f"{H}/bodies/{name}")


def me(name):
    return f"urn:body:{name}:"


def heard(who, whom, typ=END):
    return [e["data"] for e in r.entries(f"body_{who}_events") if e["ce_type"] == typ and e["data"].get("source") == me(whom)]


def texts(who, whom):
    return [d["text"] for d in heard(who, whom)]


def at(s):
    return datetime.fromisoformat(s.replace("Z", "+00:00")).timestamp()


def say(who, text):
    return tool(f"{H}/bodies/{who}/mcp", "speak_aloud", {"text": text})


def saying(who, text):
    """who says text in the background; a function that waits for the answer."""
    got = []
    t = threading.Thread(target=lambda: got.append(say(who, text)))
    t.start()

    def answer():
        t.join()
        return got[0]
    return answer


def occupy(name, location):
    code, out = send("PUT", f"{S}/occupants/{name}", {"location": location, "body": f"{H}/bodies/{name}"})
    check(code < 300, f"{name} is in the {location}")


def begun(who, whom, n):
    wait(f"{who} to hear {whom} begin", lambda: len(heard(who, whom, START)) >= n, seconds=20)


for loc in ("tavern", "square"):
    send("PUT", f"{S}/locations/{loc}", {"title": loc, "sources": []})
SILENT = {"recognize": []}  # what an ear told in words is opened with
for name, spec in {"mira": {"barge_in": True, "hearing": SILENT}, "olaf": {"barge_in": True, "hearing": SILENT},
                   "bruno": {"hearing": SILENT}, "clara": {}}.items():
    code, out = send("PUT", f"{H}/bodies/{name}", {"senses": ["hearing"], "voice": "tone_plain", "language": "en", **spec})
    check(code == 201, f"body {name} made: {code}")
for name in ("mira", "olaf", "bruno", "clara"):
    wait(f"{name}'s ear", lambda: body(name)["ears"][0]["sense"])
for name in ("mira", "olaf", "bruno"):
    occupy(name, "tavern")
mouth, ear = body("mira")["mouth"], body("olaf")["ears"][0]
check(mouth["targets"]["olaf"] == ear["audio_in"] and mouth["words"]["olaf"] == ear["hearing_in"],
      f"space paired Mira's mouth with Olaf's ear in sound and in words: {mouth}")

# A tap on Olaf's ear, for the sound.
tap = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
tap.bind(("", 5004))
packets = []
threading.Thread(target=lambda: [packets.append(tap.recv(65536)) for _ in iter(int, 1)], daemon=True).start()
code, _ = send("PUT", f"{H}/bodies/olaf/ear/taps/listener", {"to": "demo:5004"})
check(code == 201, "somebody listens to Olaf's ear")

# --- a phrase ----------------------------------------------------------------
LINE = "Good evening, Olaf, is it still snowing outside?"
answer = saying("mira", LINE)
begun("olaf", "mira", 1)
check(texts("olaf", "mira") == [], "Olaf hears Mira begin, her words are not there yet")
out = answer()
check(out["spoken"] == LINE and out["listeners"] == 2, f"Mira has said it: {out}")
wait("Olaf to hear the words", lambda: texts("olaf", "mira"), seconds=5)
d, s = heard("olaf", "mira")[0], heard("olaf", "mira", START)[0]
check(d["text"] == LINE and d["request_id"] == s["request_id"] and "model" not in d, f"and hears them exact: {d}")
long = at(d["ended_at"]) - at(d["started_at"])
check(abs(long - 0.06 * len(LINE)) < 0.7, f"from her beginning to her end, {long:.2f} s of about {0.06 * len(LINE):.2f}")
check(len(packets) > 0.8 * long * 50, f"the tap got the sound: {len(packets)} packets")
check(get(ENGINES + "/calls")["transcriptions"] == 0, "no transcription was asked for")

# --- cut, both ways ------------------------------------------------------------
STORY = "Once upon a time there was a harbour where nobody ever slept, and every ship that came in was given a name."
for speaker, other in (("mira", "olaf"), ("olaf", "mira")):
    before = len(texts(other, speaker))
    answer = saying(speaker, STORY)
    begun(other, speaker, before + 1)
    refused = say(other, "But I only wanted to say")
    check(refused["spoken"] == "" and refused["completion_cause"] == "barge-in", f"{other} does not begin over {speaker}: {refused}")
    time.sleep(1.5)
    say("bruno", "Fire!")
    out = answer()
    check(out["completion_cause"] == "barge-in" and 0 < len(out["spoken"]) < len(STORY) and STORY.startswith(out["spoken"]),
          f"{speaker}, hearing Bruno in words, is cut: {out}")
    for listener in (other, "bruno"):
        wait(f"{listener} to hear the end", lambda: len(heard(listener, speaker)) == len(heard(listener, speaker, START)), seconds=5)
        check(texts(listener, speaker)[-1] == out["spoken"], f"{listener} heard of it what was spoken: {out['spoken']!r}")

# --- a closed ear ----------------------------------------------------------------
send("PUT", f"{H}/bodies/olaf/ear", {"open": False})
time.sleep(0.5)
before, taken = len(heard("olaf", "mira", START)), len(packets)
SECRET = "Now that he cannot hear us, listen."
say("mira", SECRET)
wait("Bruno to hear it", lambda: SECRET in texts("bruno", "mira"), seconds=5)
time.sleep(1)
check(len(heard("olaf", "mira", START)) == before and SECRET not in texts("olaf", "mira") and len(packets) == taken,
      "Olaf's ear closed: he heard nothing, nor did his tap, and Bruno did")
send("PUT", f"{H}/bodies/olaf/ear", {"open": True})

# --- going out and coming in while she speaks ------------------------------------
n = len(heard("bruno", "mira", START))
answer = saying("mira", STORY)
begun("bruno", "mira", n + 1)
occupy("bruno", "square")
wait("Bruno's end of it", lambda: len(heard("bruno", "mira")) == n + 1, seconds=5)
d = heard("bruno", "mira")[-1]
check(d["completion_cause"] == "no-match" and d["text"] == "", "Bruno went out: he heard a voice, not what it said")
occupy("bruno", "tavern")
check(answer()["spoken"] == STORY, "Mira said it to its end")
wait("Olaf to hear all of it", lambda: STORY in texts("olaf", "mira"), seconds=5)
time.sleep(0.5)
check(len(heard("bruno", "mira", START)) == n + 1, "Bruno, back in the middle, was told none of it")
say("mira", "Welcome back, Bruno.")
wait("Bruno to hear the next", lambda: "Welcome back, Bruno." in texts("bruno", "mira"), seconds=5)

# --- no phrase twice, no start without its end --------------------------------------
for who in ("mira", "olaf", "bruno"):
    es = [e for e in r.entries(f"body_{who}_events") if e["ce_type"] in (START, END)]
    starts = [e["data"]["request_id"] for e in es if e["ce_type"] == START]
    ends = [e["data"]["request_id"] for e in es if e["ce_type"] == END]
    check(sorted(starts) == sorted(ends) and len(set(starts)) == len(starts), f"{who}: {len(starts)} starts, each with its one end")
check(texts("olaf", "mira").count(LINE) == 1 and texts("olaf", "mira").count(STORY) == 1, "nobody heard a phrase twice")
said = get(ENGINES + "/calls")
check(said["transcriptions"] == 0 and said["speech"] >= 8, f"all of it with no transcription, the voice as ever: {said}")

# --- an ear left to recognise ---------------------------------------------------------
occupy("clara", "tavern")
say("mira", "And this is Clara.")
wait("Clara to hear it both ways", lambda: len(heard("clara", "mira")) == 2, seconds=15)
check(sorted(texts("clara", "mira")) == ["And this is Clara.", "as the recogniser heard it"] and get(ENGINES + "/calls")["transcriptions"] == 1,
      "Clara, whose ear still recognises speech, hears it twice: such an ear is not for a world in words")
print("PASS")
PY
