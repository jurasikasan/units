#!/bin/sh
# What one is doing (UNIT-318), on the stack of things.yaml: the demo is whoever
# runs the world, and the heads of alice and bob in a library. It checks:
#   - alice sits down to write (her own act): bob sees it once, something that
#     happened; her head reads on body://now how others see her;
#   - she picks up a book and forgets to say anything: she is still writing;
#   - bob looks around twice: the library's own record says who does what, the
#     same both times, and alice's looks are the record they were before;
#   - her head falls silent and the world says she dozes off at the desk
#     (PUT /bodies/alice/state): bob sees it once; she is told it too;
#   - carol comes in and sees a girl in a blue dress, asleep;
#   - alice gets up and goes: seen no longer asleep and leaving, and doing
#     nothing in the hall;
#   - bob sleeps while a vase is put beside him and carol is taken away: he sees
#     nothing of it, and on waking what is there now.
set -eu
exec python3 -u - <<'PY'
import json, sys, time
import urllib.request as u
sys.path.insert(0, "/")
from lib import Redis, check, get, send, tool, wait

H, S = "http://bodies:8080", "http://space:8080"
LOOKS = {"alice": "a girl in a blue dress", "bob": "a small man in a yellow raincoat", "carol": "a tall woman in a grey coat"}
WRITES, SLEEPS = "sitting at a desk, writing in a notebook", "asleep, her head on the desk"
r = Redis()


def mcp(name):
    return f"{H}/bodies/{name}/mcp"


def now_of(name):
    """What name's head reads that its own sense says is so now."""
    body = json.dumps({"jsonrpc": "2.0", "id": 1, "method": "resources/read", "params": {"uri": "body://now"}}).encode()
    req = u.Request(mcp(name), data=body, headers={"Content-Type": "application/json", "Accept": "application/json, text/event-stream"})
    told = json.loads(json.load(u.urlopen(req, timeout=10))["result"]["contents"][0]["text"])
    return next((t["text"] for t in told if t["channel"] == "proprioception"), "")


def last_id(name):
    got = r.command("XREVRANGE", f"body_{name}_events", "+", "-", "COUNT", "1")
    return got[0][0] if got else "0-0"


def sees(name, mark):
    """name's sight since mark: (from whom, the words, is it a state, the visit)."""
    out = []
    for _, fields in r.command("XRANGE", f"body_{name}_events", "(" + mark, "+") or []:
        e = dict(zip(fields[::2], fields[1::2]))
        if e["ce_type"] == "sightrecog.recognition-complete":
            d = json.loads(e["data"])
            out.append((d.get("source"), d["text"], d.get("is_state", False), d.get("visit")))
    return out


def after(name, mark, n, what):
    """Exactly n things seen by name since mark, in order."""
    wait(what, lambda: len(sees(name, mark)) >= n, seconds=30)
    return sees(name, mark)


def look(name, n):
    mark = last_id(name)
    tool(mcp(name), "look_around", {})
    got = after(name, mark, n, f"{name} to look around")
    for s in got:
        print(f"   {name} sees {s[0]} {s[1]!r}{' (a state)' if s[2] else ''}")
    return got


def way(name, to, text):
    return {"name": name, "to": to, "appearance": [{"type": "text", "text": text}]}


for loc, title, exits in (("hall", "The Hall", [way("doors", "library", "the doors of a library")]),
                          ("library", "The Library", [way("doors", "hall", "double doors to the hall")])):
    send("PUT", f"{S}/locations/{loc}", {"title": title, "sources": [], "exits": exits})
send("PUT", f"{S}/things/book", {"description": "a grey book", "location": "library"})
for n in LOOKS:
    code, _ = send("PUT", f"{H}/bodies/{n}", {"description": LOOKS[n], "senses": ["sight", "proprioception"]})
    check(code in (200, 201), f"body {n} made with an eye and a sense of itself")
for n in LOOKS:
    wait(f"{n}'s eye with sight behind it", lambda: get(f"{H}/bodies/{n}")["eyes"][0]["sense"])
for n, loc in (("alice", "library"), ("bob", "library"), ("carol", "hall")):
    send("PUT", f"{S}/occupants/{n}", {"location": loc, "body": f"{H}/bodies/{n}"})
wait("alice to feel her empty hands", lambda: now_of("alice") == "Your hands are empty now.", seconds=30)
before = look("bob", 4)
her = [s for s in before if s[0] == "urn:body:alice:"]
check(len(her) == 1 and her[0][1] == LOOKS["alice"] and before[0][1] == "This is The Library.",
      "nobody has said what she does: bob sees her looks, and the library, as ever")

mark = last_id("bob")
out = tool(mcp("alice"), "set_state", {"text": WRITES + "."})
check(out["state"]["text"] == WRITES, f"alice sits down to write, her own act: {out}")
seen = after("bob", mark, 1, "bob to see her sit down")
check(now_of("alice") == f"Others see you now: {WRITES}. Your hands are empty now.", f"she has it before her: {now_of('alice')!r}")
tool(mcp("alice"), "pick_up", {"thing": "book"})
seen = after("bob", mark, 2, "bob to see her take the book")
check(seen == [("urn:body:alice:", "is now: " + WRITES, False, None), ("urn:body:alice:", "picks up book", False, None)],
      f"bob saw each once, as what happened, and not her looks again: {[s[1] for s in seen]}")
first = look("bob", 3)
check(first[0][1] == f"This is The Library. alice: {WRITES}." and first[0][2], "looking around he sees her write still, a state of the place")
check([s for s in first if s[0] == "urn:body:alice:"] == her, "and her looks are the very record they were: nothing new to a mind")
check(look("bob", 3) == first, "a second look is the same to the last field")

mark = last_id("bob")
code, out = send("PUT", f"{H}/bodies/alice/state", {"text": SLEEPS})
check(code == 200 and get(f"{H}/bodies/alice")["state"]["text"] == SLEEPS, "her head is silent; the world says she dozes off")
after("bob", mark, 1, "bob to see her doze off")
check(send("PUT", f"{H}/bodies/alice/state", {"text": SLEEPS})[1] == out, "said again, it is since the same moment")
wait("alice to be told", lambda: now_of("alice") == f"Others see you now: {SLEEPS}. In your hands now: book (a grey book).", seconds=15)
check(True, f"she is told it with what she holds: {now_of('alice')!r}")
look("bob", 3)
dozed = [s for s in sees("bob", mark) if "is now" in s[1]]
check(dozed == [("urn:body:alice:", "is now: " + SLEEPS, False, None)], f"bob saw her doze off once: {dozed[0][1]!r}")

mark = last_id("carol")
tool(mcp("carol"), "go", {"exit": "doors"})
wait("carol to see the library", lambda: [s for s in sees("carol", mark) if s[0] == "urn:body:bob:"], seconds=30)
got = {s[0]: s[1] for s in sees("carol", mark)}
check(got["urn:space:library:"] == f"This is The Library. alice: {SLEEPS}." and got["urn:body:alice:"] == LOOKS["alice"],
      "carol comes in and sees a girl in a blue dress, asleep at the desk")

mark = last_id("bob")
tool(mcp("alice"), "go", {"exit": "doors"})
seen = after("bob", mark, 2, "bob to see her leave")
check([s[1] for s in seen] == ["is no longer: " + SLEEPS, "leaves by doors"], f"alice gets up and goes: {[s[1] for s in seen]}")
check("state" not in get(f"{H}/bodies/alice"), "in the hall she does nothing in particular")
wait("alice to be told", lambda: now_of("alice") == "In your hands now: book (a grey book).", seconds=15)
check(look("bob", 3)[0][1] == "This is The Library.", "and the library says nothing of her any more")

check(send("POST", f"{H}/bodies/bob/sleep", {})[0] == 200, "bob falls asleep")
mark = last_id("bob")
send("PUT", f"{S}/things/vase", {"description": "a blue vase", "location": "library"})
code, _ = send("PUT", f"{S}/occupants/carol", {"location": "hall", "body": f"{H}/bodies/carol"})
time.sleep(2)
check(code == 200 and sees("bob", mark) == [], "a vase is put beside him and carol taken away: he sees nothing of it")
send("POST", f"{H}/bodies/bob/wake", {"why": "it is morning"})
wait("bob to see where he is", lambda: any(s[0] == "urn:thing:vase:" for s in sees("bob", mark)), seconds=30)
there = {s[0]: s[1] for s in sees("bob", mark)}
check(there == {"urn:space:library:": "This is The Library.", "urn:space:library:doors:": "double doors to the hall", "urn:thing:vase:": "a blue vase"},
      f"he wakes and sees what is there now, with no look around: {list(there.values())}")
print("PASS: dozing")
PY
