"""The heads of three bodies at one table, and space, of pause.yaml. Pasha
talks at length; the others speak up in the middle of it. It checks:
  - with no pause_wait the phrase is lost whole, at once, as it was;
  - with it, two who wait for one pause are both said whole, one after the
    other, and everybody hears every word;
  - three who begin at the same moment, again and again, come to be said whole;
  - no pause in time is told in words, with who was speaking;
  - a phrase taken back while it waits is not said;
  - a phrase already sounding is cut as ever."""

import sys
import threading
import time
sys.path.insert(0, "/")
from lib import Redis, acts, check, get, send, tool, wait

H = "http://bodies:8080"
START, END = "speechrecog.start-of-input", "speechrecog.recognition-complete"
NAMES = ("pasha", "mira", "guest")
STORY = "Once upon a time there was a harbour where nobody ever slept, and every ship that came in was given a name."
r = Redis()


def heard(who, whom, typ=END):
    return [e["data"] for e in Redis().entries(f"body_{who}_events")
            if e["ce_type"] == typ and e["data"].get("source") == f"urn:body:{whom}:"]


def seat(name, **spec):
    """name's body made of spec, its mouth and the others' paired in words."""
    code, _ = send("PUT", f"{H}/bodies/{name}", {"senses": ["hearing"], "voice": "silent_any", "language": "en",
                                                "hearing": {"recognize": []}, "barge_in": True, **spec})
    check(code in (200, 201), f"body {name} made, {spec or 'the pause_wait of the host'}: {code}")
    wait(f"{name}'s ear", lambda: get(f"{H}/bodies/{name}")["ears"][0]["sense"])


def pair():
    for a in NAMES:
        for b in NAMES:
            if a != b:
                code, _ = send("PUT", f"{H}/bodies/{a}/mouth/targets/{b}",
                               {"in": get(f"{H}/bodies/{b}")["ears"][0]["hearing_in"], "as": f"urn:body:{a}:"})
                if code not in (200, 201):
                    raise SystemExit(f"FAIL: {a} and {b} not paired: {code}")


class Saying(threading.Thread):
    def __init__(self, who, *lines):
        super().__init__(daemon=True)
        self.who, self.lines, self.outs = who, lines, []
        self.start()

    def run(self):
        for line in self.lines:
            t0 = time.monotonic()
            out = tool(f"{H}/bodies/{self.who}/mcp", "speak_aloud", {"text": line})
            self.outs.append((line, out, time.monotonic() - t0))

    def done(self):
        self.join(timeout=100)
        check(len(self.outs) == len(self.lines), f"{self.who} has an answer to each")
        return self.outs


def pasha_talks():
    n = len(heard("guest", "pasha", START))
    s = Saying("pasha", STORY)
    wait("Pasha to begin", lambda: len(heard("guest", "pasha", START)) > n and len(heard("mira", "pasha", START)) > n, seconds=5)
    return s


def whole(s):
    for line, out, took in s.done():
        check(out["spoken"] == line and out["completion_cause"] == "normal" and out["listeners"] == 2,
              f"{s.who}, {took:.1f} s after asking, has said whole: {line!r}")


def all_hear(whom, line):
    wait(f"all to hear {whom}", lambda: all(line in [d["text"] for d in heard(w, whom)] for w in NAMES if w != whom), seconds=5)
    print(f"ok: the others heard {whom}, word for word", flush=True)


def said(name, line):
    """When line was going out of name's mouth: from its last beginning on an ear to its end."""
    d = next(d for d in heard("mira" if name != "mira" else "pasha", name) if d["text"] == line)
    return d["started_at"], d["ended_at"]


def apart(spans):
    spans = sorted(spans)
    check(all(a[1] <= b[0] for a, b in zip(spans, spans[1:])), f"nobody was said over another: {len(spans)} phrases in turn")


# --- as it was -------------------------------------------------------------------
seat("pasha")
seat("mira")
seat("guest", pause_wait="0s")
pair()
p = pasha_talks()
_, out, took = Saying("guest", "May I say something?").done()[0]
check(out == {"spoken": "", "completion_cause": "barge-in", "listeners": 2} and took < 1, f"no wait: lost at once, as it was: {out}")
whole(p)

# --- two wait for one pause ----------------------------------------------------------
seat("guest")
pair()
p = pasha_talks()
time.sleep(1)
two = [Saying("guest", "May I say something?"), Saying("mira", "I would like to know that too.")]
whole(p)
for s in two:
    whole(s)
    all_hear(s.who, s.lines[0])
apart([said("pasha", STORY), *(said(s.who, s.lines[0]) for s in two)])

# --- three at once, again and again ------------------------------------------------------
three = [Saying(n, f"This is {n}, good evening.", f"And {n} once more.") for n in NAMES]
for s in three:
    whole(s)
apart([said(s.who, line) for s in three for line in s.lines])
for s in three:
    for line in s.lines:
        all_hear(s.who, line)

# --- no pause in time -----------------------------------------------------------------------
seat("guest", pause_wait="2s")
pair()
p = pasha_talks()
_, out, took = Saying("guest", "Is anybody listening?").done()[0]
check(out["spoken"] == "" and out["completion_cause"] == "barge-in" and 1.9 < took < 3, f"no pause in 2 s: {took:.1f} s")
check(out["completion_reason"] == "not said, nobody heard it: urn:body:pasha was speaking, and no pause came in 2s", out["completion_reason"])

# --- taken back, while Pasha still talks ----------------------------------------------------------
def piece(text, **how):
    return tool(f"{H}/bodies/mira/mcp", "speak_aloud", {"text": text}, meta={"phrase": {"id": "p1", **how}})


check(piece("Never mind.", more=True) == {"open": True, "listeners": 0, "spoken": ""}, "a phrase that grows waits, taking its pieces")
piece("", stop=True)
last = wait("the act's end", lambda: [e for e in acts(Redis().entries("body_mira_events"), "speak_aloud")
                                      if e["data"]["args"]["text"] == "Never mind."], seconds=3)[0]["data"]
check(last["result"] == {"spoken": "", "completion_cause": "cancelled", "listeners": 2}, f"stopped by her head, nothing is said: {last['result']}")
whole(p)

# --- already sounding -----------------------------------------------------------------------------
p = pasha_talks()
time.sleep(2)
send("POST", f"{H}/bodies/pasha/ear/in", [{"bn": "urn:dev:door:", "n": "start-of-input", "vs": "speech"}], {"Content-Type": "application/senml+json"})
_, out, _ = p.done()[0]
check(out["completion_cause"] == "barge-in" and out["spoken"] and STORY.startswith(out["spoken"]) and "completion_reason" not in out,
      f"a phrase already sounding is cut as ever, and not said again: {out}")
print("PASS")
