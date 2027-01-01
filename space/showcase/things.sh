#!/bin/sh
# Things (UNIT-149): the demo is whoever runs the world, and the bodies'
# heads. It checks:
#   - a phone registered with its MCP Registry server.json (its remote's
#     token given as a header value, its appearance content parts, UNIT-155)
#     lies in the tavern; GET never tells the token and tells its appearance;
#     a and b there see it, from urn:thing:phone:;
#   - a picks it up: the phone's tools appear on a's MCP, a dials through it
#     (space's kept token reached the phone), and sees the phone's screen;
#   - a gives it to b in the tavern: gone from a's MCP, on b's;
#   - b asks to pick up a ship, which the painting's words name, and the
#     painting, part of the place: refused by space in words that are true,
#     the act's own answer, which nobody sees;
#   - two hands, the body's: b, holding the phone and a cup, picks up no key,
#     and a, its hands full, is given none of b's;
#   - b moves to the square, carrying it, and drops it there: gone from both
#     a and b, and c in the square sees it lie there;
#   - c picks it up; the world breaks it (PUT state broken, said the older
#     way, with a description): still c's, its tools gone; mended: back;
#   - those there see who picked up, gave, dropped it, from that body, once
#     (UNIT-266); the one who did it does not;
#   - exits (UNIT-284): the square and the tavern lead to each other; c, holding
#     the phone, goes through the arch into the tavern: b, left, sees it leave
#     by the arch, a sees it come in by the door, each once; c sees what place
#     it is; entered_at is the walk's and an equal PUT leaves it; a wrong exit
#     and one that leads nowhere are refused and c stays;
#   - what the hands hold, as proprioception says it: a body's head reads on
#     body://now each thing by its id and what it looks like, the cup, which
#     has no server, and the broken phone too, and empty hands as empty; true
#     after pick_up, give, being given one, drop and a walk; and b, given the
#     phone, feels it put in its hand;
#   - space.thing-* on space_events, one for each of these.
set -eu
exec python3 -u - <<'PY'
import json, sys
import urllib.request as u
sys.path.insert(0, "/")
from lib import Redis, check, get, send, tool, wait

H, S = "http://bodies:8080", "http://space:8080"
DESC = {"a": "a tall woman in a grey coat", "b": "a small man in a yellow raincoat", "c": "a grey dog with one ear up"}
PHONE_DESC = "a black phone with a cracked screen"
PHONE = [{"type": "text", "text": PHONE_DESC}]
SERVER = {  # the phone's server.json, as it would be registered with the MCP Registry
    "$schema": "https://static.modelcontextprotocol.io/schemas/2025-12-11/server.schema.json",
    "name": "io.github.example/phone", "title": "Phone", "description": "A phone: dial, hang up, a screen.",
    "version": "1.0.0",
    "remotes": [{"type": "streamable-http", "url": "http://phone:8080/mcp",
                 "headers": [{"name": "Authorization", "description": "Bearer token", "isRequired": True, "isSecret": True}]}]}
r = Redis()


def tools(name):
    """tools/list on a body's MCP: the names its head is offered now."""
    body = json.dumps({"jsonrpc": "2.0", "id": 1, "method": "tools/list", "params": {}}).encode()
    req = u.Request(f"{H}/bodies/{name}/mcp", data=body,
                    headers={"Content-Type": "application/json", "Accept": "application/json, text/event-stream"})
    return sorted(t["name"] for t in json.load(u.urlopen(req, timeout=10))["result"]["tools"])


def now_of(name):
    """What name's head reads that its own sense says is so now; None when it says nothing."""
    body = json.dumps({"jsonrpc": "2.0", "id": 1, "method": "resources/read", "params": {"uri": "body://now"}}).encode()
    req = u.Request(f"{H}/bodies/{name}/mcp", data=body,
                    headers={"Content-Type": "application/json", "Accept": "application/json, text/event-stream"})
    told = json.loads(json.load(u.urlopen(req, timeout=10))["result"]["contents"][0]["text"])
    return next((t["text"] for t in told if t["channel"] == "proprioception"), None)


def holds(name, want, when):
    says = "Your hands are empty now."
    if want:
        says = "In your hands now: " + "; ".join(f"{t} ({want[t]})" for t in sorted(want)) + "."
    wait(f"{name}'s head to read {says!r}", lambda: now_of(name) == says, seconds=15)
    check(True, f"{when}: {name}'s head reads {says!r}")


def refused(name, t, args, why):
    """The act is refused, its answer why."""
    body = {"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": t, "arguments": args}}
    code, out = send("POST", f"{H}/bodies/{name}/mcp", body, {"Accept": "application/json, text/event-stream"})
    res = out["result"]
    check(code == 200 and res.get("isError") and res["content"][0]["text"] == why, f"{name}'s {t}({args}) is refused: {res['content'][0]['text']}")


def has_phone(name):
    return "phone__dial" in tools(name)


def last_id(stream):
    got = r.command("XREVRANGE", stream, "+", "-", "COUNT", "1")
    return got[0][0] if got else "0-0"


def seen_after(name, mark, source, text=None):
    """name's sight recognitions after mark from source (with text in it)."""
    out = []
    for _, fields in r.command("XRANGE", f"body_{name}_events", "(" + mark, "+") or []:
        e = dict(zip(fields[::2], fields[1::2]))
        d = json.loads(e.get("data") or "null") or {}
        if e["ce_type"] == "sightrecog.recognition-complete" and d.get("source") == source \
                and (text is None or text in (d.get("text") or "")):
            out.append(d)
    return out


def act(name, t, args):
    out = tool(f"{H}/bodies/{name}/mcp", t, args)
    check(out == args, f"{name}'s {t}({args}) done")


def thing():
    return get(f"{S}/things/phone")


space0 = last_id("space_events")

# --- three bodies with an eye; a and b in the tavern, c in the square -------
for n in "abc":
    code, out = send("PUT", f"{H}/bodies/{n}", {"description": DESC[n], "senses": ["sight", "proprioception"]})
    check(code in (200, 201), f"body {n} made with an eye: {code}")
for n in "abc":
    wait(f"{n}'s eye with sight behind it", lambda: get(f"{H}/bodies/{n}")["eyes"][0]["sense"])
for n, loc in (("a", "tavern"), ("b", "tavern"), ("c", "square")):
    code, _ = send("PUT", f"{S}/occupants/{n}", {"location": loc, "body": f"{H}/bodies/{n}"})
    check(code == 201, f"{n} in the {loc}")
    holds(n, {}, "come in")
marks = {n: last_id(f"body_{n}_events") for n in "abc"}

# --- the phone, registered by its server.json, lies in the tavern -----------
code, out = send("PUT", f"{S}/things/phone", {"appearance": PHONE, "location": "tavern", "server": SERVER,
                                             "headers": {"Authorization": "Bearer showcase-token"}})
print("PUT /things/phone:", code, out)
check(code == 201 and out["location"] == "tavern" and out["state"] == "whole", "the phone made, lying in the tavern")
check(out["appearance"] == PHONE and "description" not in out, "its appearance told as given, content parts")
check("showcase-token" not in json.dumps(out) and "showcase-token" not in json.dumps(thing())
      and "showcase-token" not in json.dumps(get(f"{S}/things?location=tavern")),
      "its token is never told back")
for n in "ab":
    wait(f"{n} to see the phone", lambda: seen_after(n, marks[n], "urn:thing:phone:", PHONE_DESC), seconds=30)
check(True, "a and b in the tavern see it lie there, from urn:thing:phone:")
check(not seen_after("c", marks["c"], "urn:thing:phone:"), "c in the square does not")
check(not has_phone("a") and not has_phone("b"), "lying there, it is in nobody's hands")

# --- a picks it up and dials ------------------------------------------------
def did(name, mark, who, what):
    """what who did, seen by name after mark: once, and an occurrence (UNIT-266)."""
    got = wait(f"{name} to see that {who} {what}", lambda: seen_after(name, mark, f"urn:body:{who}:", what), seconds=30)
    check(len(got) == 1 and got[0]["text"] == what and "is_state" not in got[0], f"{name} sees {who}: {what!r}, once, an occurrence")


mark, mine = last_id("body_b_events"), last_id("body_a_events")
act("a", "pick_up", {"thing": "phone"})
did("b", mark, "a", "picks up phone")
check(not seen_after("a", mine, "urn:body:a:"), "a, who did it, is not told")
wait("the phone's tools on a's MCP", lambda: has_phone("a"), seconds=30)
check(thing()["held_by"] == "a" and [t["id"] for t in get(f"{S}/things?held_by=a")] == ["phone"],
      "it is a's: GET /things/phone held_by a, its tools on a's MCP")
held = get(f"{H}/bodies/a")["held"]
check(held[0]["id"] == "phone" and held[0]["mcp"] == "http://phone:8080/mcp" and held[0]["answers"],
      "a's body holds it, the url from the server.json's streamable-http remote, and it answers")
holds("a", {"phone": PHONE_DESC}, "picked up")
mark = last_id("body_a_events")
out = tool(f"{H}/bodies/a/mcp", "phone__dial", {"number": "112"})
check(out == {"calling": "112"}, "a dials through it: the token space kept reached the phone")
wait("the screen on a's eye", lambda: seen_after("a", mark, "urn:thing:phone:", "calling 112"), seconds=30)
check(True, "a sees the phone's screen, from urn:thing:phone: — the same source as the phone lying there")

# --- a gives it to b ----------------------------------------------------------
mark = last_id("body_b_events")
act("a", "give", {"thing": "phone", "to": "b"})
did("b", mark, "a", "gives phone to b")
wait("the phone in b's hands", lambda: has_phone("b"), seconds=30)
wait("the phone out of a's", lambda: not has_phone("a"), seconds=30)
check(thing()["held_by"] == "b", "given: gone from a's MCP, on b's, held by b")
holds("a", {}, "given away")
holds("b", {"phone": PHONE_DESC}, "given one")
wait("b to feel it put in its hand", lambda: [e for e in r.entries("body_b_events")
     if e["ce_type"] == "propriorecog.recognition-complete" and e["ce_source"] == "/bodies/b/proprioception"
     and e["data"]["text"] == f"a put phone ({PHONE_DESC}) in your hand."], seconds=30)
check(not [e for e in r.entries("body_a_events") if e["ce_type"] == "propriorecog.recognition-complete"],
      "b feels a put the phone in its hand; a, whose own acts they were, feels nothing happen")

# --- a refusal, the act's own answer -----------------------------------------
others, mine = last_id("body_a_events"), last_id("body_b_events")
refused("b", "pick_up", {"thing": "ship"}, "Nothing called ship can be picked up here.")
refused("b", "pick_up", {"thing": "painting"}, "The painting is part of the place and cannot be picked up.")
check(not seen_after("a", others, "urn:body:b:") and not seen_after("b", mine, "urn:space:tavern:"), "nobody sees it, b's own eye neither")

# --- two hands, the body's ----------------------------------------------------
for t in ("cup", "key", "rope"):
    send("PUT", f"{S}/things/{t}", {"description": f"a {t}", "location": "tavern"})
act("b", "pick_up", {"thing": "cup"})
holds("b", {"cup": "a cup", "phone": PHONE_DESC}, "a cup, which has no server, picked up")
check([(h["id"], h.get("mcp", "")) for h in get(f"{H}/bodies/b")["held"]] == [("cup", ""), ("phone", "http://phone:8080/mcp")],
      "GET /bodies/b tells both held, the cup with no MCP")
refused("b", "pick_up", {"thing": "key"}, "Your hands are full: you hold cup, phone.")
check(get(f"{S}/things/key").get("location") == "tavern", "b holds two things and picks up no third: the key lies there still")
for t in ("key", "rope"):
    act("a", "pick_up", {"thing": t})
refused("b", "give", {"thing": "cup", "to": "a"}, "The hands of a are full.")
check(get(f"{S}/things/cup")["held_by"] == "b", "a's hands are full: the cup stays b's")
for t in ("cup", "key", "rope"):
    send("DELETE", f"{S}/things/{t}")
holds("a", {}, "taken out of the world")
holds("b", {"phone": PHONE_DESC}, "taken out of the world")

# --- b carries it to the square and drops it there ---------------------------
code, _ = send("PUT", f"{S}/occupants/b", {"location": "square", "body": f"{H}/bodies/b"})
check(code == 200 and has_phone("b"), "b moves to the square, carrying the phone")
mark = last_id("body_c_events")
act("b", "drop", {"thing": "phone"})
did("c", mark, "b", "drops phone")
wait("the phone out of b's hands", lambda: not has_phone("b"), seconds=30)
check(not has_phone("a") and thing()["location"] == "square" and "held_by" not in thing(),
      "dropped in the square: gone from both a and b, lying in the square")
wait("c to see it lie there", lambda: seen_after("c", mark, "urn:thing:phone:", PHONE_DESC), seconds=30)
check(True, "c in the square sees it lie there")
holds("b", {}, "dropped")

# --- c picks it up; the world breaks it, and mends it ------------------------
act("c", "pick_up", {"thing": "phone"})
wait("the phone in c's hands", lambda: has_phone("c"), seconds=30)
code, out = send("PUT", f"{S}/things/phone", {"description": PHONE_DESC, "held_by": "c", "server": SERVER, "state": "broken"})
check(code == 200 and out["state"] == "broken", "whoever runs the world breaks it: PUT state broken, headers left as kept")
wait("the broken phone out of c's hands", lambda: not has_phone("c"), seconds=30)
check("mcp" not in get(f"{H}/bodies/c")["held"][0] and thing()["held_by"] == "c", "broken: still c's, its tools gone")
holds("c", {"phone": PHONE_DESC}, "broken")
code, _ = send("PUT", f"{S}/things/phone", {"description": PHONE_DESC, "held_by": "c", "server": SERVER, "state": "whole"})
wait("the mended phone in c's hands", lambda: has_phone("c"), seconds=30)
out = tool(f"{H}/bodies/c/mcp", "phone__dial", {"number": "911"})
check(out == {"calling": "911"}, "mended: reached again with the token kept, c dials")

# --- exits: c goes on foot, holding the phone (UNIT-284) ----------------------
def way(name, to, text):
    return {"name": name, "to": to, "appearance": [{"type": "text", "text": text}]}


check("exits" not in get(f"{S}/locations/square"), "a location without exits tells none")
for loc, exits in (("square", [way("arch", "tavern", "an arch into the tavern's yard"), way("well", "underworld", "a dry well")]),
                   ("tavern", [way("door", "square", "a door to the square")])):
    was = get(f"{S}/locations/{loc}")
    code, out = send("PUT", f"{S}/locations/{loc}", {"title": was["title"], "sources": was["sources"], "exits": exits})
    check(code == 200 and out["exits"] == exits, f"the {loc} written with its exits: " + ", ".join(e["name"] + " to " + e["to"] for e in exits))
marks = {n: last_id(f"body_{n}_events") for n in "abc"}
was = get(f"{S}/occupants/c")
act("c", "go", {"exit": "door"})
wait("c to see there is no door", lambda: seen_after("c", marks["c"], "urn:space:square:", "There is no exit called door here."), seconds=30)
act("c", "go", {"exit": "well"})
wait("c to see that the well leads nowhere", lambda: seen_after("c", marks["c"], "urn:space:square:", "The well leads nowhere."), seconds=30)
check(get(f"{S}/occupants/c") == was, "a wrong exit and one that leads nowhere: c is where it was, since when it was")
act("c", "go", {"exit": "arch"})
did("b", marks["b"], "c", "leaves by arch")
did("a", marks["a"], "c", "comes in by door")
wait("a to see what c looks like", lambda: seen_after("a", marks["a"], "urn:body:c:", DESC["c"]), seconds=30)
got = wait("c to see what place it is", lambda: seen_after("c", marks["c"], "urn:space:tavern:", "This is"), seconds=30)
check(got[0]["text"] == "This is Tavern." and got[0].get("is_state") is True, f"c is told what place it came to: {got[0]['text']!r}, a state")
wait("c to see the way back", lambda: seen_after("c", marks["c"], "urn:space:tavern:door:", "a door to the square"), seconds=30)
wait("c to see a", lambda: seen_after("c", marks["c"], "urn:body:a:", DESC["a"]), seconds=30)
check(True, "c sees the tavern's door and a there")
now = get(f"{S}/occupants/c")
check(now["location"] == "tavern" and now["entered_at"] > was["entered_at"], "c is in the tavern since the walk")
check(thing()["held_by"] == "c" and has_phone("c"), "with the phone in its hands")
holds("c", {"phone": PHONE_DESC}, "gone through the arch")
code, _ = send("PUT", f"{S}/occupants/c", {"location": "tavern", "body": f"{H}/bodies/c"})
check(code == 200 and get(f"{S}/occupants/c") == now, "an equal PUT leaves entered_at as it was")
check(len(seen_after("b", marks["b"], "urn:body:c:")) == 1 and len(seen_after("a", marks["a"], "urn:body:c:")) == 2
      and not seen_after("c", marks["c"], "urn:body:c:"),
      "each told once: b that it left, a that it came and what it looks like, c nothing of itself")

# --- space_events -----------------------------------------------------------
got = []
for _, fields in r.command("XRANGE", "space_events", "(" + space0, "+") or []:
    e = dict(zip(fields[::2], fields[1::2]))
    if e["ce_type"].startswith("space.thing-") and e["ce_subject"] == "phone":
        got.append(e["ce_type"] + " " + e["ce_subject"])
        check(e["ce_source"] == "/space" and "showcase-token" not in e["data"], "a CloudEvent from /space, no token in it")
print("space_events:", got)
check(got == ["space.thing-made phone", "space.thing-picked-up phone", "space.thing-given phone",
              "space.thing-dropped phone", "space.thing-picked-up phone", "space.thing-broken phone",
              "space.thing-mended phone"], "space.thing-* for each, the thing's id as subject")
check(get(f"{S}/health")["counts"]["refused"] == 5, "space counted the five refusals that were its to tell")
print("PASS: things")
PY
