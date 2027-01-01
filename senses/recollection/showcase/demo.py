"""Alice meets Pasha. What she keeps of him comes to her mind as one more
percept, in the request his words start, and starts nothing itself."""
import json
import socket
import threading
import time
import urllib.request
import uuid
from datetime import datetime, timezone
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

ALICE = "00000000-0000-0000-0000-0000000a11ce"
CARDS = f"http://memory:8101/owners/{ALICE}/cards"
PASHA, MIRA = "urn:body:pasha:", "urn:body:mira:"
ASKED = []


class Model(BaseHTTPRequestHandler):
    def do_POST(self):
        ASKED.append(json.loads(self.rfile.read(int(self.headers["Content-Length"]))))
        raw = json.dumps({"choices": [{"index": 0, "message": {"role": "assistant", "content": "Hm."}}]}).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(raw)))
        self.end_headers()
        self.wfile.write(raw)

    def log_message(self, *_):
        pass


threading.Thread(target=ThreadingHTTPServer(("0.0.0.0", 8000), Model).serve_forever, daemon=True).start()
redis = socket.create_connection(("redis", 6379)).makefile("rwb")


def command(*args):
    redis.write(b"*%d\r\n" % len(args) + b"".join(b"$%d\r\n%s\r\n" % (len(a), a) for a in (str(x).encode() for x in args)))
    redis.flush()
    return reply()


def reply():
    line = redis.readline()[:-2]
    kind, rest = line[:1], line[1:]
    if kind == b"$":
        return None if rest == b"-1" else redis.read(int(rest) + 2)[:-2].decode()
    if kind == b"*":
        return [reply() for _ in range(int(rest))]
    if kind == b"-":
        raise SystemExit("redis: " + rest.decode())
    return rest.decode()


def call(method, url, body):
    req = urllib.request.Request(url, json.dumps(body).encode(), method=method,
                                 headers={"Content-Type": "application/json", "Accept": "application/json, text/event-stream"})
    return json.load(urllib.request.urlopen(req))


def perceive(sense, source, text, **more):
    """One percept on the body's stream, as the body republishes its senses'."""
    at = datetime.now(timezone.utc).isoformat(timespec="milliseconds").replace("+00:00", "Z")
    resource, kind = {"hearing": ("speechrecog", "speech"), "sight": ("sightrecog", "description")}[sense]
    data = {"request_id": uuid.uuid4().hex[:8], "input_type": kind, "completion_cause": "success", "source": source,
            "text": text, "started_at": at, "ended_at": at, **more}
    command("XADD", "body_alice_events", "*", "ce_specversion", "1.0", "ce_id", uuid.uuid4(), "ce_source", f"/bodies/alice/{sense}",
            "ce_type", f"{resource}.recognition-complete", "ce_subject", ALICE, "ce_time", at,
            "ce_datacontenttype", "application/json", "data", json.dumps(data))


def told():
    return [json.loads(dict(zip(f[::2], f[1::2]))["data"]) for _, f in command("XRANGE", events, "-", "+")]


def check(ok, what):
    if not ok:
        print(json.dumps({"told": told(), "last request": ASKED[-1:]}, ensure_ascii=False, indent=1))
        raise SystemExit("FAIL: " + what)
    print("ok:", what)


def until(ready, seconds=8):
    end = time.monotonic() + seconds
    while not ready() and time.monotonic() < end:
        time.sleep(0.05)
    return ready()


def new_words():
    """What the last thought was about: the moments since the one before."""
    out = []
    for m in reversed(ASKED[-1]["messages"]):
        if m["role"] != "user":
            break
        c = m["content"]
        out.insert(0, c if isinstance(c, str) else "\n".join(p.get("text", "") for p in c))
    return "\n".join(out)


print("\n== Alice keeps a card of Pasha")
card = call("POST", CARDS, {"marks": [{"sense": "sight", "value": PASHA}, {"sense": "hearing", "value": PASHA}]})["id"]
lines = [{"says": "what", "text": "makes coffee in the cafe", "by": "seen"},
         {"says": "what", "text": "was a sailor once", "by": "told", "teller": MIRA},
         {"says": "toward_me", "text": "warm, takes me for another Alice", "by": "guessed"}]
call("POST", f"{CARDS}/{card}/versions", {"after": 0, "name": "Pasha", "lines": lines, "feeling": 0.5})

print("\n== she is given the sense, and a mind that reads it beside her body")
opened = call("POST", "http://recollection:8080/mcp", {"jsonrpc": "2.0", "id": 1, "method": "tools/call",
              "params": {"name": "open", "arguments": {"name": "alice", "owner": ALICE}}})
events = opened["result"]["structuredContent"]["events"]
call("PUT", "http://brain:8080/brains/alice", {"subject": ALICE, "senses": ["body_alice_events", events], "keep": "4s,recollection:5m",
     "policy": {"model_url": "http://demo:8000/v1", "model": "any", "images": False}})
check(events == "recollection_alice_events", "its stream is " + events)

print("\n== a voice behind a door: nobody she knows")
perceive("hearing", "urn:body:stranger:", "Anybody home?")
check(until(lambda: len(ASKED) == 1), "it starts a thought")
check("remember" not in new_words() and not told(), "nothing comes to mind")

print("\n== Pasha comes in and speaks")
perceive("sight", PASHA, "a man in an apron", is_state=True, visit="v1")
perceive("hearing", PASHA, "Alice! The usual?")
check(until(lambda: len(ASKED) == 2), "one thought of it")
words = new_words()
print(words)
check("apron" in words and "The usual?" in words, "what is seen and heard")
check(" recollection, pasha] What you remember of Pasha, from before, not from now:" in words, "the card beside them, from whom they are")
check("You saw: makes coffee" in words and "mira told you: was a sailor" in words and "You guess (toward you): warm" in words,
      "seen, told by Mira and guessed are told apart")

print("\n== he goes on talking")
for i in range(6):
    perceive("hearing", PASHA, f"And then, number {i}…")
    time.sleep(0.7)
time.sleep(1.5)
check(len(told()) > 1 and len({(t["text"], t["visit"]) for t in told()}) == 1, f"the card was told {len(told())} times, on one visit")
check(len(ASKED) > 2 and json.dumps(ASKED[-1]).count("What you remember of Pasha") == 1, "her mind has it once: the rest were repeats")

print("\n== she thinks him over; the card alone starts no thought")
lines[1] = {"says": "what", "text": "never was at sea", "by": "told", "teller": PASHA}
call("POST", f"{CARDS}/{card}/versions", {"after": 1, "name": "Pasha", "lines": lines, "feeling": 0.5})
thoughts, tellings = len(ASKED), len(told())
perceive("sight", PASHA, "a man in an apron", is_state=True, visit="v1")  # a look around: a repeat to the mind
check(until(lambda: len(told()) == tellings + 1) and "pasha told you: never was at sea" in told()[-1]["text"], "the changed card is told")
time.sleep(4)
check(len(ASKED) == thoughts, "and starts nothing")
perceive("hearing", "urn:body:stranger:", "Anybody at all?")
check(until(lambda: len(ASKED) == thoughts + 1) and "never was at sea" in new_words(), "it goes with the next thought, whoever starts it")

print("\n== he is away, and back")
visit = told()[-1]["visit"]
time.sleep(6.5)
perceive("hearing", PASHA, "Me again.")
check(until(lambda: len(ASKED) == thoughts + 2) and "never was at sea" in new_words(), "he comes to mind anew")
check(told()[-1]["visit"] != visit, "on another visit")
print("\nPASS")
