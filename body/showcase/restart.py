"""The bodies' heads, and space, of restart.yaml. Mira speaks; Olaf's ear is
told her words and tapped, Clara hears her by the sound; Olaf has an eye. Then
hearing, sight and speaking are killed and started one at a time, nothing else
is, and nobody says or shows anything until each body has its sense again."""

import socket
import sys
import threading
import time
sys.path.insert(0, "/")
from lib import Redis, check, get, send, tool, wait

H = "http://bodies:8080"
BOUND = 5 + 3  # BODY_SENSE_CHECK, and an open that failed once (BODY_RETRY)
END = "speechrecog.recognition-complete"
r = Redis()


def do(what, unit):
    print(f"do: {what} {unit}", flush=True)
    sys.stdin.readline()


def health(name):
    return get(f"{H}/health")["bodies"][name]


def session(name, organ):
    return health(name)["organs"][organ].get("session")


def percepts(name, typ):
    """What was heard or seen; an input that ended with no words is not that."""
    return [e for e in r.entries(f"body_{name}_events") if e["ce_type"] == typ and e["data"].get("text")]


for name, spec in {"mira": {"voice": "tone_plain"},
                   "olaf": {"senses": ["hearing", "sight"], "hearing": {"recognize": []}},
                   "clara": {"senses": ["hearing"]}}.items():
    code, out = send("PUT", f"{H}/bodies/{name}", {"language": "en", **spec})
    check(code == 201, f"body {name} made: {code}")
wait("the ears and the eye", lambda: session("olaf", "ear") and session("olaf", "eye") and session("clara", "ear"))
olaf, clara = get(f"{H}/bodies/olaf"), get(f"{H}/bodies/clara")
for name, aim in {"olaf": {"to": olaf["ears"][0]["audio_in"], "in": olaf["ears"][0]["hearing_in"]},
                  "clara": {"to": clara["ears"][0]["audio_in"]}}.items():
    code, _ = send("PUT", f"{H}/bodies/mira/mouth/targets/{name}", {"as": "urn:body:mira:", **aim})
    check(code == 201, f"Mira's mouth is paired with {name}'s ear")
mouth = get(f"{H}/bodies/mira")["mouth"]
tap = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
tap.bind(("", 5004))
packets = []
threading.Thread(target=lambda: [packets.append(tap.recv(65536)) for _ in iter(int, 1)], daemon=True).start()
code, _ = send("PUT", f"{H}/bodies/olaf/ear/taps/listener", {"to": "demo:5004"})
check(code == 201, "somebody listens to Olaf's ear")


def say_and_hear(line):
    """Mira says line; Olaf has it word for word, once, Clara by the sound,
    the tap its packets; all under the labels they always had."""
    had = {n: len(percepts(n, END)) for n in ("olaf", "clara")}
    tapped = len(packets)
    out = tool(f"{H}/bodies/mira/mcp", "speak_aloud", {"text": line})
    check(out["spoken"] == line, f"Mira says {line!r}")
    for n, text in (("olaf", line), ("clara", "as the recogniser heard it")):
        got = wait(f"{n} to hear it", lambda: percepts(n, END)[had[n]:], seconds=10)
        check(len(got) == 1 and got[0]["data"]["text"] == text and got[0]["data"]["source"] == "urn:body:mira:"
              and got[0]["ce_source"] == f"/bodies/{n}/hearing", f"{n} hears it, by the same names: {got[0]['data']['text']!r}")
    check(len(packets) - tapped > 50, f"the tap gets its sound: {len(packets) - tapped} packets")


def show_and_see(what):
    had = len(percepts("olaf", "sightrecog.recognition-complete"))
    code, _ = send("POST", f"{H}/bodies/olaf/eye/in", [{"bn": "urn:dev:wall:", "n": "description", "vs": what}],
                   {"Content-Type": "application/senml+json"})
    check(code == 202, "Olaf's eye takes what it is shown")
    got = wait("Olaf to see it", lambda: percepts("olaf", "sightrecog.recognition-complete")[had:], seconds=10)
    check(got[0]["ce_source"] == "/bodies/olaf/sight", f"Olaf sees: {what}")


def crash(unit, organs, down):
    """unit killed, down for so many seconds, started; each (body, organ) has
    a new session within the bound."""
    was = {o: session(*o) for o in organs}
    lost = {n: health(n)["lost"] for n, _ in organs}
    do("kill", unit)
    if down:
        time.sleep(down)
        for n, organ in organs:
            v = health(n)["organs"][organ]
            check(v.get("answers") is False, f"{unit} is down, and {n}'s health says so: {organ} {v}")
    do("start", unit)
    since = time.monotonic()
    wait("a new session behind each", lambda: all(session(*o) not in (None, was[o]) for o in organs), seconds=30)
    took = time.monotonic() - since
    check(took < BOUND, f"{unit} is back, and {took:.1f} s later so is each session, nobody having said or shown a thing")
    for n, organ in organs:
        h = health(n)
        check(h["lost"] == lost[n] + 1 and "answers" not in h["organs"][organ], f"{n}'s health counts it: lost {h['lost']}")


ears = [("olaf", "ear"), ("clara", "ear")]
say_and_hear("Good evening, is it still snowing outside?")
show_and_see("a lamp on the wall")
eye = session("olaf", "eye")
crash("hearing", ears, 0)  # so short that no check met it down
say_and_hear("Did you hear that noise just now?")
crash("hearing", ears, 12)
say_and_hear("It went quiet for a while, did it not?")
check(session("olaf", "eye") == eye, "his eye was not touched by it")
crash("sight", [("olaf", "eye")], 12)
show_and_see("the lamp is out")
check(get(f"{H}/bodies/mira")["mouth"] == mouth, "Mira's mouth is paired as it was")

do("kill", "speaking")
do("start", "speaking")
wait("speaking", lambda: get("http://speaking:8080/health"), seconds=20)
say_and_hear("And I have a voice as well.")


# --- speaking gone in the middle of a phrase (UNIT-293) ------------------------
LONG = "This much was said. Speaking will not live to see the end of this sentence, which is a long one, so that it is caught in it."


def caught(what, back, bound):
    """speaking killed while Mira is in LONG's second sentence, and started
    again if back; her act ends within the bound, Olaf is told the first."""
    had = len(percepts("olaf", END))
    got = []
    t = threading.Thread(target=lambda: got.append(send("POST", f"{H}/bodies/mira/mcp", {
        "jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": "speak_aloud", "arguments": {"text": LONG}}},
        {"Accept": "application/json, text/event-stream"})))
    marks = len(r.entries("speech_events"))
    t.start()
    wait("her second sentence", lambda: [e for e in r.entries("speech_events")[marks:]
                                         if e["ce_type"] == "speechsynth.speech-marker" and e["data"]["text"].startswith("Speaking")], seconds=20)
    do("kill", "speaking")
    if back:
        do("start", "speaking")
    since = time.monotonic()
    t.join(timeout=60)
    took = time.monotonic() - since
    check(got and took < bound, f"{what}: her act ended {took:.1f} s later, within {bound}")
    out = got[0][1]["result"]
    check(out.get("isError") and out["content"][0]["text"].startswith("speaking: gone in the middle of the phrase")
          and out["content"][0]["text"].endswith('"This much was said."'), f"and says so: {out['content'][0]['text']}")
    heard = wait("Olaf to be told its end", lambda: percepts("olaf", END)[had:], seconds=5)
    check([e["data"]["text"] for e in heard] == ["This much was said."], "Olaf is told what is known to have been said")


caught("speaking killed and back", True, 5 + 1 + 3)  # BODY_SENSE_CHECK, the last word's second, its start
say_and_hear("Now I can speak again.")
caught("speaking killed and away", False, 4 * 5 + 1 + 3)  # up to 5 s to the first question, three of 5 s unanswered
since = time.monotonic()
code, out = send("POST", f"{H}/bodies/mira/mcp", {"jsonrpc": "2.0", "id": 1, "method": "tools/call",
                 "params": {"name": "speak_aloud", "arguments": {"text": "Is it still away?"}}},
                 {"Accept": "application/json, text/event-stream"})
took = time.monotonic() - since
check(out["result"].get("isError") and took < 15, f"the next act, speaking still away, fails after {took:.1f} s: {out['result']['content'][0]['text'][:90]}")
do("start", "speaking")
wait("speaking", lambda: get("http://speaking:8080/health"), seconds=20)
say_and_hear("And again, as if nothing had been.")
began = time.monotonic()
say_and_hear("Slowly does it, there is no hurry.")
check(time.monotonic() - began > 25, f"a voice {time.monotonic() - began:.0f} s in the making is waited for")
print("PASS")
