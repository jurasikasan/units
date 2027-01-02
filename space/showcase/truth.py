"""Space alone knows where one is and what it holds (UNIT-329). The demo is the
application that asks for bodies to be in the world, and their heads; truth.sh
kills and starts what it names. It checks:
  - b goes on foot to the square; asked again and again to be in the world, with
    no location named, it stays there, since when it came;
  - a leaves the world and is nobody's to see; what it holds nobody says; asked
    back, it is where it was with what it held;
  - a place written anew is so after space's restart, seed file or not;
  - space killed: the bodies hold what they held, and an act says space is silent;
    space started with no Postgres is not there at all, and nobody is taken for gone;
  - the bodies' host killed, a key put in a's hand meanwhile: made again, a holds
    what space says, and both refuse it a third thing in the same words."""

import sys
import time

from lib import check, get, send, tool, wait

H, S = "http://bodies:8080", "http://space:8080"
LOOKS = {"a": "a tall woman in a grey coat", "b": "a small man in a yellow raincoat"}


def do(what, unit):
    print("do:", what, unit, flush=True)
    sys.stdin.readline()


def make(name):
    code, out = send("PUT", f"{H}/bodies/{name}", {"description": LOOKS[name], "senses": ["sight", "proprioception"]})
    check(code in (200, 201), f"body {name} on its host: {code}")


def want(name, **where):
    """The application's only word: be in the world."""
    return send("PUT", f"{S}/occupants/{name}", {"body": f"{H}/bodies/{name}", **where})


def body_holds(name):
    held = get(f"{H}/bodies/{name}")["held"]
    return None if held is None else [t["id"] for t in held]


def space_holds(name):
    return [t["id"] for t in get(f"{S}/occupants/{name}/held")["things"]]


def agree(name, ids, when):
    wait(f"{name}'s body and space to agree on {ids}", lambda: body_holds(name) == ids == space_holds(name), seconds=20)
    check(True, f"{when}: {name} holds {ids}, by its body and by space")


def error(name, act, args):
    call = {"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": act, "arguments": args}}
    _, out = send("POST", f"{H}/bodies/{name}/mcp", call, {"Accept": "application/json, text/event-stream"})
    check(out["result"].get("isError"), f"{name}'s {act}({args}) is not done")
    return out["result"]["content"][0]["text"]


def up(url):
    wait(url, lambda: get(url)["status"] == "ok", seconds=30)


def way(to, name):
    return {"name": name, "to": to, "appearance": [{"type": "text", "text": "a door"}]}


for n in "ab":
    make(n)
code, out = want("a")
check(code == 400 and "unknown_location" in out, f"never in the world and no place named: {out.strip()}")
for n in "ab":
    check(want(n, location="tavern")[0] == 201, f"{n} in the tavern")
for t in ("cup", "key", "rope"):
    check(send("PUT", f"{S}/things/{t}", {"description": f"a {t}", "location": "tavern"})[0] == 201, f"a {t} there")

# --- on foot, and asked to be in the world -----------------------------------
tavern = get(f"{S}/locations/tavern")
code, _ = send("PUT", f"{S}/locations/tavern", {"title": "The Tavern, rebuilt", "sources": tavern["sources"], "exits": [way("square", "door")]})
check(code == 200, "the tavern written anew, with a door to the square")
tool(f"{H}/bodies/b/mcp", "go", {"exit": "door"})
walked = get(f"{S}/occupants/b")
check(walked["location"] == "square", "b goes through the door")
for _ in range(3):
    code, out = want("b")
    check(code == 200 and out == walked, "asked to be in the world, b is where it walked to, since then")

# --- out of the world and back -----------------------------------------------
tool(f"{H}/bodies/a/mcp", "pick_up", {"thing": "cup"})
agree("a", ["cup"], "picked up")
check(send("DELETE", f"{S}/occupants/a")[0] == 204, "a leaves the world")
check("a" not in get(f"{S}/locations/tavern")["occupants"] and [o["name"] for o in get(f"{S}/occupants")] == ["b"], "a is nowhere to be seen")
gone = get(f"{S}/absent/a")
check(gone["location"] == "tavern" and body_holds("a") is None, "space remembers it was in the tavern; what it holds nobody says")
code, out = want("a")
check(code == 201 and out["location"] == "tavern", "asked back, a is in the tavern")
agree("a", ["cup"], "back in the world")

# --- space killed, and back before its Postgres ------------------------------
do("kill", "space")
check(body_holds("a") == ["cup"], "space is silent: a holds what it held")
check(error("a", "drop", {"thing": "cup"}).startswith("space: "), "and its drop says that space is silent")
do("kill", "space_db")
do("start", "space")
time.sleep(5)
check(body_holds("a") == ["cup"], "space with no Postgres: nobody is taken for gone, a holds what it held")
do("start", "space_db")
do("restart", "space")
up(f"{S}/health")
check(get(f"{S}/occupants/b") == walked and get(f"{S}/occupants/a")["location"] == "tavern", "each is where it was")
check(get(f"{S}/locations/tavern")["title"] == "The Tavern, rebuilt", "the tavern is as it was changed, not as the seed has it")
agree("a", ["cup"], "after space's restart")

# --- the bodies' host killed, a thing moved meanwhile ------------------------
do("kill", "bodies")
code, _ = send("PUT", f"{S}/things/key", {"description": "a key", "held_by": "a"})
check(code == 200, "a key put in a's hand while its host is down")
do("start", "bodies")
up(f"{H}/health")
for n in "ab":
    make(n)
agree("a", ["cup", "key"], "after its host's restart")
agree("b", [], "after its host's restart")
why = error("a", "pick_up", {"thing": "rope"})
check(why == "Your hands are full: you hold cup, key.", why)
tool(f"{H}/bodies/a/mcp", "drop", {"thing": "cup"})
agree("a", ["key"], "dropped")
check(get(f"{S}/occupants/b") == walked, "b is still where it walked to")
print("PASS: truth")
