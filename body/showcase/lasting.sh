#!/bin/sh
# Acts that last: the demo is the application, space, Pasha, and the model behind
# Alice's brain and Boris's. Each has a book; a page of it, and a search in it,
# take 12 seconds. It checks:
#   - given the book in words, Alice lets them pass before she reads: nothing
#     that lasts begins while who spoke waits for an answer;
#   - Alice reads, Boris searches; Pasha begins to speak: Alice's reading is
#     broken off as he begins, at the book too, and Boris's search is not;
#   - Pasha asks, and Alice's mind chooses the book again: it is refused, and she
#     answers him while Boris still searches; Boris answers when it is done;
#   - Alice's memory says in words what broke her reading off and by whom;
#   - then she takes the book up again by herself; Boris's answer breaks it off
#     once more, she lets it pass, and reads on from where she was to the end;
#   - Pasha's "mhm" breaks nothing off.
set -eu
exec python3 -u - <<'PY'
import json, os, re, sys, threading, time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
sys.path[:0] = ["/", os.environ.get("LIB", "/")]
from lib import Redis, acts, check, get, send, wait

H = os.environ.get("BODIES", "http://bodies:8080")
BRAINS = os.environ.get("BRAINS", "http://brains:8080")
THREADS = os.environ.get("THREADS", "http://threads:8085")
MODEL = os.environ.get("MODEL", "http://demo:8000")
BOOKS = os.environ.get("BOOKS", "http://books:8080")
REDIS = os.environ.get("REDIS", "redis:6379").split(":")
SUBJECTS = {"alice": "00000000-0000-0000-0000-0000000a11ce", "boris": "00000000-0000-0000-0000-00000000b0b0"}
DOES = {"alice": ("book__read", {}), "boris": ("book__search", {"word": "ship"})}
CAUSE = "Broken off before its end: pasha began to speak."


def words(content):
    return content if isinstance(content, str) else " | ".join(p.get("text", "") for p in content or [])


refused = []  # whose calls were


def choose(who, messages):
    """Both minds: given the book, or broken off in it, they take it up. Asked
    something, Boris answers; Alice takes the book up again, and answers when
    that is refused. Else they let it pass."""
    does = DOES[who]
    no = messages[-1]["role"] == "tool" and "was not done" in words(messages[-1]["content"])
    if no:
        refused.append(who)
        messages = messages[:-2]
    new, book = "", False  # what is new comes after the last thing they did themselves
    for m in messages:
        new = "" if m["role"] in ("assistant", "tool", "system") else new + words(m["content"]) + "\n"
        book = book or m["role"] == "user" and re.search(r"\bbook\b", words(m["content"])) \
            or m["role"] == "tool" and "Broken off" in words(m["content"])
        if any(c["function"]["name"] == does[0] for c in m.get("tool_calls") or []):
            book = False
    asked = "dinner" in new
    if asked and (no or who == "boris"):
        return "speak_aloud", {"text": f"Yes, {who} is coming."}
    return does if (asked or book) and not no else ("skip_turn", {})


class Model(BaseHTTPRequestHandler):

    def do_POST(self):
        req = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        who = req["model"]
        name, args = choose(who, req["messages"])
        msg = {"role": "assistant", "content": "…", "tool_calls": [
            {"id": f"call_{time.monotonic_ns()}", "type": "function", "function": {"name": name, "arguments": json.dumps(args)}}]}
        out = json.dumps({"id": "x", "object": "chat.completion", "created": 0, "model": who, "choices": [
            {"index": 0, "finish_reason": "tool_calls", "message": msg}]}).encode()
        self.send_response(200)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(out)))
        self.end_headers()
        self.wfile.write(out)

    def log_message(self, *args):
        pass


threading.Thread(target=ThreadingHTTPServer(("", 8000), Model).serve_forever, daemon=True).start()
r = Redis(REDIS[0], int(REDIS[1]))


def begun(who, tool):
    return [e for e in r.entries(f"body_{who}_events") if e["ce_type"] == "body.act-start" and e["data"]["tool"] == tool]


def done(who, tool, n=1):
    got = acts(r.entries(f"body_{who}_events"), tool)
    return got[n - 1]["data"] if len(got) >= n else None


def whole():
    """Alice's readings that came to the end of a page."""
    return [e["data"] for e in acts(r.entries("body_alice_events"), "read") if not e["data"]["is_error"]]


def pasha(*records, to=("alice", "boris")):
    for who in to:
        code, _ = send("POST", f"{H}/bodies/{who}/ear/in", [{"bn": "urn:body:pasha:", **rec} for rec in records],
                       {"Content-Type": "application/senml+json"})
        check(code == 202, f"{who} hears pasha: {[rec['vs'] for rec in records]}")


def memory(who):
    threads = get(f"{THREADS}/threads?member={SUBJECTS[who]}")
    return json.dumps(get(f"{THREADS}/threads/{threads[0]['id']}/entries?tail=true&limit=200"), ensure_ascii=False)


START = {"n": "start-of-input", "vs": "speech"}
for who in SUBJECTS:
    code, out = send("PUT", f"{H}/bodies/{who}", {"senses": ["hearing"], "voice": "silent_any", "hearing": {"recognize": []}})
    check(code == 201, f"{who} is made: {code}")
    wait(f"{who}'s ear", lambda: get(f"{H}/bodies/{who}")["ears"][0]["sense"], seconds=30)
    send("PUT", f"{H}/bodies/{who}/held/book", {"description": "a thick book", "mcp": BOOKS + "/mcp"})
    wait(f"{who}'s book", lambda: get(f"{H}/bodies/{who}")["held"][0]["answers"], seconds=30)
for who, other in (("alice", "boris"), ("boris", "alice")):
    send("PUT", f"{H}/bodies/{who}/mouth/targets/{other}", {"in": f"{H}/bodies/{other}/ear/in", "as": f"urn:body:{who}:"})
    # acts that are to last need an act_timeout longer than they are
    code, out = send("PUT", f"{BRAINS}/brains/{who}", {
        "subject": SUBJECTS[who], "body": f"{H}/bodies/{who}", "acts_in_row": 4, "act_timeout": "60s",
        "policy": {"model_url": MODEL + "/v1", "model": who, "images": False}})
    check(code == 201, f"a brain is put behind {who}: {code}")

pasha(START, {"n": "speech", "vs": "Here is a book for you both."})
wait("Alice to read", lambda: begun("alice", "read"), seconds=20)
wait("Boris to search", lambda: begun("boris", "search"), seconds=20)
check(refused == ["alice"] and done("alice", "skip_turn"), "Alice lets Pasha's words pass before she reads, and Boris just searches")
time.sleep(3)
at = time.time()
pasha(START)
read = wait("her reading to be broken off", lambda: done("alice", "read"), seconds=5)
print(f"{time.time() - at:.1f}s after he began:", read["error"])
check(read["is_error"] and read["error"].startswith("cancelled: "), "Alice's reading ends as Pasha begins to speak")
time.sleep(1)
pasha({"n": "speech", "vs": "Are you coming to dinner?"})
said = wait("Alice to answer", lambda: done("alice", "speak_aloud"), seconds=10)
check(said["result"]["spoken"] == "Yes, alice is coming." and not done("boris", "search"), "she answers him while Boris still searches")
check(refused == ["alice"] * 2 and len(begun("alice", "read")) == 1, "she chose the book again, and it did not begin before the answer")
found = wait("Boris to find it", lambda: done("boris", "search"), seconds=20)
check(not found["is_error"] and "pages 3 and 41" in json.dumps(found["result"]), "Boris's search was not broken off")
wait("Boris to answer", lambda: done("boris", "speak_aloud"), seconds=20)
print("ok: Boris answers after it")
check(CAUSE in memory("alice"), f"Alice's memory says: {CAUSE}")
check("Broken off" not in memory("boris"), "and Boris's nothing of the kind")

again = wait("Alice to read to the end", whole, seconds=30)[0]
check("Broken off before its end: boris" in memory("alice"), "Boris's answer broke her reading off too, and she went back to it by herself")
print("the book:", again["result"]["content"][0]["text"])
check("You went on from 0%" not in json.dumps(again["result"]) and "You went on from" in json.dumps(again["result"]), "she goes on from where she was")

# A backchannel, for a brain that knows what one is.
code, _ = send("PUT", f"{BRAINS}/brains/alice", {
    "subject": SUBJECTS["alice"], "body": f"{H}/bodies/alice", "acts_in_row": 1, "act_timeout": "60s",
    "backchannel": {"list": {"*": ["mhm"]}}, "policy": {"model_url": MODEL + "/v1", "model": "alice", "images": False}})
check(code == 200, "Alice's brain is told what a backchannel is")
before = len(begun("alice", "read"))
pasha(START, {"n": "speech", "vs": "And the next page of the book."}, to=("alice",))
wait("Alice to read on", lambda: len(begun("alice", "read")) > before, seconds=20)
pasha(START, to=("alice",))
time.sleep(0.4)
pasha({"n": "speech", "vs": "Mhm."}, to=("alice",))
wait("the page to end", lambda: len(begun("alice", "read")) == len(acts(r.entries("body_alice_events"), "read")), seconds=25)
check(len(whole()) == 2, "his “mhm” breaks nothing off")
print("PASS")
PY
