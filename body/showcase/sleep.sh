#!/bin/sh
# Sleep: the demo is the application, space, Tikhon, and the model behind
# Alice's brain. It checks:
#   - told good night, Alice's model calls fall_asleep; GET /bodies/alice says
#     asleep: true, and how she is seen; her stream says body.fell-asleep;
#   - Tikhon and Mira talk beside her: not a word of it is on her stream, her
#     model is asked nothing and her memory has none of it;
#   - her name, in another case of it, wakes her: body.woke says by whom; her
#     model is told that she slept, how long and what woke her, and hears what
#     was said; what went by is not in what it is shown;
#   - the application puts her to sleep and wakes her over HTTP, saying why;
#   - a cup put in her hand wakes her.
set -eu
exec python3 -u - <<'PY'
import json, os, sys, threading, time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
sys.path[:0] = ["/", os.environ.get("LIB", "/")]
from lib import Redis, acts, check, get, send, wait

H = os.environ.get("BODIES", "http://bodies:8080")
BRAINS = os.environ.get("BRAINS", "http://brains:8080")
THREADS = os.environ.get("THREADS", "http://threads:8085")
MODEL = os.environ.get("MODEL", "http://demo:8000")
REDIS = os.environ.get("REDIS", "redis:6379").split(":")
ALICE, SUBJECT = H + "/bodies/alice", "00000000-0000-0000-0000-0000000a11ce"
TALK = [("tikhon", "The soup was far too salty."), ("mira", "Nobody asked you to eat it."), ("tikhon", "She sleeps. Speak lower.")]
ASKED = []


def words(content):
    return content if isinstance(content, str) else " | ".join(p.get("text", "") for p in content or [])


class Model(BaseHTTPRequestHandler):
    """Alice's mind: goes to sleep when told good night, wakes up whenever it
    is asked and may, else lets it pass."""

    def do_POST(self):
        req = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        tools = [t["function"]["name"] for t in req.get("tools") or []]
        # What is new comes after the last thing she did herself.
        new = ""
        for m in req["messages"]:
            new = "" if m["role"] in ("assistant", "tool", "system") else new + words(m["content"]) + "\n"
        ASKED.append({"tools": sorted(tools), "new": new, "all": "\n".join(words(m.get("content")) for m in req["messages"])})
        call = None
        if "Good night" in new and "fall_asleep" in tools:
            call = {"name": "fall_asleep", "arguments": json.dumps({"text": "her head on the desk"})}
        elif "wake_up" in tools:
            call = {"name": "wake_up", "arguments": "{}"}
        elif "skip_turn" in tools:
            call = {"name": "skip_turn", "arguments": "{}"}
        msg = {"role": "assistant", "content": "…"}
        if call:
            msg["tool_calls"] = [{"id": f"call_{len(ASKED)}", "type": "function", "function": call}]
        out = json.dumps({"id": "x", "object": "chat.completion", "created": 0, "model": "alice", "choices": [
            {"index": 0, "finish_reason": "tool_calls" if call else "stop", "message": msg}]}).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(out)))
        self.end_headers()
        self.wfile.write(out)

    def log_message(self, *args):
        pass


threading.Thread(target=ThreadingHTTPServer(("", 8000), Model).serve_forever, daemon=True).start()
r = Redis(REDIS[0], int(REDIS[1]))


def stream(*types):
    return [e for e in r.entries("body_alice_events") if not types or e["ce_type"] in types]


def says(who, text):
    code, out = send("POST", ALICE + "/ear/in", [{"bn": f"urn:body:{who}:", "n": "start-of-input", "vs": "speech"}, {"n": "speech", "vs": text}],
                     {"Content-Type": "application/senml+json"})
    check(code == 202, f"{who}: {text}")


def state():
    return get(ALICE).get("state") or {}


def woken(n):
    got = stream("body.woke")
    return got[-1]["data"] if len(got) == n else None


code, out = send("PUT", ALICE, {"description": "a tall woman in a grey coat", "senses": ["hearing", "sight", "proprioception"],
                                "hearing": {"recognize": []}, "wake_words": ["Alice", "Алис*"]})
check(code == 201, f"Alice is made, woken by her name in two languages: {code}")
wait("her senses", lambda: get(ALICE)["ears"][0]["sense"] and get(ALICE)["eyes"][0]["sense"], seconds=30)
code, out = send("PUT", BRAINS + "/brains/alice", {"subject": SUBJECT, "body": ALICE, "acts_in_row": 4,
                                                   "policy": {"model_url": MODEL + "/v1", "model": "alice", "images": False}})
check(code == 201, f"a brain is put behind her: {code}")

says("tikhon", "Good night, Alice.")
wait("her to fall asleep", lambda: state().get("asleep"), seconds=30)
check(state()["text"] == "asleep, her head on the desk", f"she is seen: {state()}")
check(stream("body.fell-asleep")[-1]["data"]["by"] == "itself", "her stream says she fell asleep, by herself")
wait("the thought to end", lambda: acts(stream(), "fall_asleep"), seconds=10)
time.sleep(2)  # whatever that thought still brings on
before, at = len(ASKED), len(stream())
for who, text in TALK:
    says(who, text)
wait("the talk to go by her", lambda: get(H + "/health")["bodies"]["alice"]["slept_through"] >= 2 * len(TALK), seconds=10)
time.sleep(4)  # longer than a brain waits to think
check(len(stream()) == at, "nothing of it is on her stream")
check(len(ASKED) == before and state().get("asleep"), "her model is not asked, she sleeps on")

says("tikhon", "Алису зовут к столу!")
w = wait("her to wake", lambda: woken(1), seconds=10)
print("woke:", w)
check(w["by"] == "words" and w["source"] == "urn:body:tikhon:" and "state" not in get(ALICE), "her name woke her, and she is seen awake")
last = wait("her model to be told", lambda: next((a for a in ASKED[before:] if "You wake up" in a["all"]), None), seconds=20)
print("her model is shown:", last["new"])
check("You wake up: tikhon said “Алису”. You slept for" in last["new"] and "Алису зовут к столу!" in last["new"],
      "she is told that she slept and what woke her, and hears it")
check("fall_asleep" in last["tools"] and "wake_up" not in last["tools"], "she can act again")

code, out = send("POST", ALICE + "/sleep", {})
check(code == 200 and out["text"] == "asleep" and out["asleep"] is True, f"the application puts her to sleep: {out}")
check(stream("body.fell-asleep")[-1]["data"]["by"] == "host", "and can tell it by the event")
check(send("PUT", ALICE + "/state", {"text": "standing"})[0] == 409, "asleep, she is not said to stand")
check(send("POST", ALICE + "/wake", {"why": "it is morning"})[0] == 204, "it wakes her")
w = wait("her to wake", lambda: woken(2), seconds=10)
check(w["by"] == "host" and w["text"].startswith("You wake up: it is morning. You slept for "), f"she is told why: {w['text']}")

send("POST", ALICE + "/sleep", {})
check(send("PUT", ALICE + "/held/cup", {"description": "a cup of tea", "by": "tikhon"})[0] == 204, "Tikhon puts a cup in her hand")
w = wait("her to wake", lambda: woken(3), seconds=10)
check(w["by"] == "hand" and "tikhon gave you the cup" in w["text"], f"it wakes her: {w['text']}")
wait("her model to be told of the cup", lambda: "tikhon put cup" in ASKED[-1]["all"], seconds=20)

threads = get(f"{THREADS}/threads?member={SUBJECT}")
memory = json.dumps(get(f"{THREADS}/threads/{threads[0]['id']}/entries?tail=true&limit=200"), ensure_ascii=False)
check("Good night, Alice." in memory and "You wake up" in memory, "her memory has the evening and the waking")
check(not [t for _, t in TALK if t in memory or any(t in a["all"] for a in ASKED)], "and nothing of what was said while she slept")
print("PASS")
PY
