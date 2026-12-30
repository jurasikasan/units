#!/bin/sh
# Somebody lives at the seat. A page, as seat's CONTRACT §2.2 tells one to be:
# a feed by the ids in the turns, the last turn to answer to, a draft of its
# own. It checks:
#   - with nothing perceived there is a turn, and an act is made of it;
#   - while the body speaks and nobody answers, ten things happen: each is on
#     the page within a second, told against the phrase, once, in order;
#   - an answer to a turn just replaced is refused with where to send it, and
#     sent there is done, once;
#   - a quiet room: no turn and no entry in memory for five seconds;
#   - memory holds what the feed does, in its order, and a brain made anew
#     begins its turns with the same ids;
#   - a model put in the person's place recalls it all and is asked nothing
#     until something is perceived; the slow seat after it is as it was: what
#     comes while its turn is held waits.
set -eu
exec python3 -u - <<'PY'
import json, socket, threading, time, uuid, urllib.error, urllib.request as u
from datetime import datetime, timezone

BRAIN, THREADS, MODEL, SEAT = "http://brain:8080", "http://threads:8085", "http://fake_model:8000", "http://seat:8080"
ME = "00000000-0000-0000-0000-0000000a11ce"


def call(method, url, body=None):
    req = u.Request(url, method=method, data=None if body is None else json.dumps(body).encode(),
                    headers={"Content-Type": "application/json"})
    try:
        with u.urlopen(req, timeout=30) as r:
            raw, code = r.read(), r.status
    except urllib.error.HTTPError as e:
        raw, code = e.read(), e.code
    try:
        return code, json.loads(raw or b"null")
    except ValueError:
        return code, raw.decode()


get = lambda url: call("GET", url)[1]


def check(ok, what):
    if not ok:
        raise SystemExit("FAIL: " + what)
    print("ok:", what)


def wait(what, cond, seconds=15):
    until = time.monotonic() + seconds
    while time.monotonic() < until:
        got = cond()
        if got:
            return got
        time.sleep(0.02)
    raise SystemExit("FAIL: timed out: " + what)


redis = socket.create_connection(("redis", 6379)).makefile("rwb")


def happens(text, kind="speech", source="urn:body:tom:"):
    at = datetime.now(timezone.utc).strftime("%Y-%m-%dT%H:%M:%S.%fZ")
    args = ["XADD", "ann_events", "*", "ce_specversion", "1.0", "ce_id", str(uuid.uuid4()), "ce_source", "/bodies/ann/hearing",
            "ce_type", "speechrecog.recognition-complete", "ce_subject", "ann", "ce_time", at, "ce_datacontenttype", "application/json",
            "data", json.dumps({"request_id": str(uuid.uuid4()), "completion_cause": "success", "text": text, "input_type": kind,
                                "source": source, "started_at": at, "ended_at": at})]
    redis.write(b"*%d\r\n" % len(args) + b"".join(b"$%d\r\n%s\r\n" % (len(a.encode()), a.encode()) for a in args))
    redis.flush()
    redis.read(int(redis.readline()[1:]) + 2)


class Page(threading.Thread):
    """The feed: what a turn names that is not here yet is added; a call's answer goes to its call."""

    def __init__(self):
        super().__init__(daemon=True)
        self.turn, self.turns, self.gone = None, 0, []
        self.feed = {}  # id -> {"at", "words", "calls", "answer"}, in order
        self.start()

    def run(self):
        with u.urlopen(SEAT + "/seats/ann/events") as res:
            kind = None
            for line in res:
                line = line.decode().rstrip("\n")
                if line.startswith("event: "):
                    kind = line[7:]
                elif line.startswith("data: "):
                    getattr(self, "on_" + kind)(json.loads(line[6:]))

    def on_turn(self, t):
        self.turns += 1
        req = t["request"]
        for id, m in zip(req.get("realtime", {}).get("ids", []), req["messages"]):
            if not id:
                continue
            words = m.get("content") or ""
            if not isinstance(words, str):
                words = "\n".join(p.get("text", "(picture)") for p in words)
            item = self.feed.setdefault(id, {"at": time.monotonic(), "words": words, "calls": [], "answer": None})
            if m["role"] == "tool":
                item["answer"] = words
            for c in m.get("tool_calls") or []:
                if not item["calls"]:
                    item["calls"] = [c["function"]]
        self.turn = t

    def on_gone(self, g):
        self.gone.append(g)
        if self.turn and self.turn["id"] == g["id"]:
            self.turn = None

    def has(self, words):
        return next((x for x in list(self.feed.values()) if words in x["words"]), None)


def answer(turn_id, a):
    return call("POST", f"{SEAT}/seats/ann/turns/{turn_id}/answer", a)


def say(page, text):
    """As the contract has it: to the turn held; refused as replaced, to the one it names, or the next."""
    to = wait("a turn to answer", lambda: page.turn)["id"]
    while True:
        code, body = answer(to, {"text": text})
        if code == 200:
            return
        if code not in (404, 410):
            raise SystemExit(f"FAIL: said {text!r}: {code} {body}")
        old = to
        to = (code == 410 and body["turn"]) or wait("the next turn", lambda: page.turn and page.turn["id"] != old and page.turn)["id"]


live = {"model_url": SEAT + "/v1", "model": "ann", "timeout": "10m", "images": True, "seat": True, "realtime": True}
spec = {"subject": ME, "senses": ["ann_events"], "body": MODEL + "/body", "keep": "1s", "recall": 60, "recall_low": 30, "policy": live}
page = Page()
code, made = call("PUT", BRAIN + "/brains/ann", spec)
check(code == 201 and made["policy"]["realtime"] is True, "ann is made, somebody living at her seat")

first = wait("a turn", lambda: page.turn)
check(not page.feed and [t["function"]["name"] for t in first["request"]["tools"]] == ["speak_aloud"],
      "nothing has happened, and there is a turn to act by")
say(page, "Good evening.")
wait("she speaks", lambda: any(a["text"] == "Good evening." for a in get(MODEL + "/body/acts")), 2)
hers = wait("her act in the feed, going on", lambda: next((x for x in page.feed.values() if x["calls"]), None), 2)
check(hers["answer"] is None and page.turn is not None, "said with nothing new; a turn is held while she speaks")

held, late = page.turn["id"], []
for i in range(10):
    text = f"thing {i} happens"
    at = time.monotonic()
    happens(text)
    late.append(wait(text + " on the page", lambda: page.has(text), 5)["at"] - at)
    time.sleep(0.2)
print("on the page after, ms:", [round(1000 * x) for x in late])
check(max(late) < 1, "ten things while nobody answers, each on the page within a second")
check('(while you were saying "Good evening.")' in page.has("thing 0")["words"], "told against what she was saying")
wait("the phrase over", lambda: hers["answer"], 5)
check(hers["answer"] == "said", "what came of her act joins it")
code, body = answer(held, {"text": "Coming!"})
now = page.turn["id"]
check(code == 410 and body["turn"] == now, "an answer to a replaced turn: refused, and where to send it")
check(answer(now, {"text": "Coming!"})[0] == 200 and answer(now, {"text": "Coming!"})[0] == 409, "sent there it is taken, once")
wait("said and over", lambda: any(x["calls"] and "Coming!" in x["calls"][0]["arguments"] and x["answer"] for x in page.feed.values()))
check([a["text"] for a in get(MODEL + "/body/acts")] == ["Good evening.", "Coming!"], "each done once")
time.sleep(0.5)


def memory():
    t = get(f"{THREADS}/threads?member={ME}")[0]["id"]
    out = []
    for e in get(f"{THREADS}/threads/{t}/entries?tail=true&limit=200"):
        for b in e.get("content") or []:
            if b["type"] == "text":
                out.append(b["text"])
            elif b["type"] == "tool_call":
                out.append("call " + b["args"]["text"])
    return out


turns, kept = page.turns, memory()
time.sleep(5)
check(page.turns == turns and memory() == kept, "a quiet room: no turn, no entry")
fed = [x["words"] or "call " + json.loads(x["calls"][0]["arguments"])["text"] for x in page.feed.values()]
print("the feed:", json.dumps(fed, indent=1))
check(kept == fed and len(fed) == 12, "memory is the feed, in its order, each once")
ids = list(page.feed)
call("PUT", BRAIN + "/brains/ann", {**spec, "bind": "300ms"})
wait("a turn of the brain made anew", lambda: page.turns > turns and page.turn)
time.sleep(0.5)
check(list(page.feed) == ids, "the brain made anew, the feed shows nothing twice")

code, _ = call("PUT", BRAIN + "/brains/ann/policy", {"model_url": MODEL + "/v1", "model": "ann", "images": False})
wait("the turn withdrawn", lambda: page.turn is None)
asked = lambda: [r for r in get(MODEL + "/requests") if r["model"] == "ann"]
time.sleep(2)
check(code == 200 and page.gone[-1]["reason"] == "withdrawn" and not asked(), "a model takes over: not asked of what she knows")
happens("are you still there?")
told = [t for m in wait("the model asked", asked)[0]["messages"][1:] for t in m["texts"]]
check(all(any(f"thing {i} happens" in t for t in told) for i in range(10)) and "still there" in told[-1], "it recalls all of it")

wait("the model's phrase over", lambda: len(get(MODEL + "/body/acts")) == 3 and get(MODEL + "/body/acts")[-1]["done"])
call("PUT", BRAIN + "/brains/ann/policy", {**live, "realtime": False})
happens("a slow question")
slow = wait("a slow turn", lambda: page.turn)
check("realtime" not in slow["request"], "the slow seat: a turn as a model gets it")
happens("a second question")
time.sleep(2)
check(page.turn["id"] == slow["id"] and "second question" not in json.dumps(slow), "what comes while it is held waits, as before")
counts = get(SEAT + "/health")["counts"]
print("the seat:", counts, "the brain:", {k: v for k, v in get(BRAIN + "/brains/ann")["counts"].items() if v})
call("DELETE", BRAIN + "/brains/ann")
print("PASS")
PY
