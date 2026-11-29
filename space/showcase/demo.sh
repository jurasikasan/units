#!/bin/sh
# The application on top of space. Phase one (demo.sh):
#   - three bodies made on the host, each with an ear, an eye and a mouth;
#   - a and b put in the tavern, c in the square: a and b hear each other
#     (paired, real STT), c does not;
#   - coming into the tavern, a's stream gets the bard's words as a speech
#     recognition from urn:space:tavern:bard:, and the painting as a sight
#     recognition (input_type description); a, there before, sees b come in;
#   - b looks around with its ear: the bard again on b's ear, nothing on its eye;
#   - b moves out to the square: unpaired from a, paired with c, c sees it;
#   - c is made anew on its host (another spec): paired again without a PUT,
#     and b sees it as it is now;
#   - space.entered / space.left on space_events for every move.
# Phase two (demo.sh restarted), after space is restarted: what is there is
# sent again to every occupant's every perceiving organ, no move is told,
# and the pairings stand.
set -eu
exec python3 -u - "$@" <<'EOF'
import json, sys, time
sys.path.insert(0, "/")
from lib import Redis, check, get, heard, send, tool, voice, wait

H, S = "http://bodies:8080", "http://space:8080"
BARD = "Once there lived Ragnar the Red, and the sea was his road."
PAINTING = "A ship in a storm, painted in oils, hangs over the hearth."
DESC = {"a": "a tall woman in a grey coat", "b": "a small man in a yellow raincoat", "c": "a grey dog with one ear up"}
r = Redis()


def entries_after(name, mark):
    """name's stream entries after the Redis entry id mark."""
    out = []
    for eid, fields in r.command("XRANGE", f"body_{name}_events", "(" + mark, "+") or []:
        e = dict(zip(fields[::2], fields[1::2]))
        e["data"] = json.loads(e.get("data") or "null")
        e["_id"] = eid
        out.append(e)
    return out


def last_id(stream_name):
    got = r.command("XREVRANGE", stream_name, "+", "-", "COUNT", "1")
    return got[0][0] if got else "0-0"


def speech_from(es, source, text=None):
    return [e for e in es if e["ce_type"] == "speechrecog.recognition-complete"
            and e["data"].get("source") == source and (text is None or e["data"].get("text") == text)]


def seen(es, text):
    return [e for e in es if e["ce_type"] == "sightrecog.recognition-complete"
            and e["data"].get("input_type") == "description" and e["data"].get("text") == text]


def body(name):
    return get(f"{H}/bodies/{name}")


def occupy(name, location):
    return send("PUT", f"{S}/occupants/{name}", {"location": location, "body": f"{H}/bodies/{name}"})


def moves(mark):
    out = []
    for eid, fields in r.command("XRANGE", "space_events", "(" + mark, "+") or []:
        e = dict(zip(fields[::2], fields[1::2]))
        out.append(e["ce_type"] + " " + e["ce_subject"])
    return out


if sys.argv[1:] == ["restarted"]:
    mark = r.command("GET", "space-showcase:restart")
    check(mark is not None, "phase one left its marks")
    marks = dict(m.split("=") for m in mark.split(","))
    for n, loc in (("a", "tavern"), ("b", "square"), ("c", "square")):
        check(get(f"{S}/occupants/{n}")["location"] == loc, f"space kept {n} in the {loc} across its restart")
    wait("a to take the tavern in again", lambda: (lambda es: es if speech_from(es, "urn:space:tavern:bard:", BARD)
             and seen(es, PAINTING) else None)(entries_after("a", marks["a"])), seconds=60)
    check(True, "restarted, space sent what is there to a's ear and eye again: the bard and the painting")
    wait("b to see c again", lambda: seen(entries_after("b", marks["b"]), DESC["c"] + ", made anew"), seconds=60)
    wait("c to see b again", lambda: seen(entries_after("c", marks["c"]), DESC["b"]), seconds=60)
    check(True, "and to every occupant's eye what is there: b sees c, c sees b")
    check(moves(marks["space"]) == [], "a restart tells no move on space_events")
    check(body("b")["mouth"]["targets"].get("c") == body("c")["ears"][0]["audio_in"]
          and not body("a")["mouth"]["targets"], "the pairings stand: b with c, a with nobody")
    print("PASS: space restarted")
    sys.exit(0)

space0 = last_id("space_events")

# --- three bodies on the host, each an ear, an eye and a mouth -------------
for n in "abc":
    code, out = send("PUT", f"{H}/bodies/{n}", {"description": DESC[n], "senses": ["hearing", "sight"],
                                               "voice": "piper_lessac", "language": "en"})
    check(code in (200, 201), f"body {n} made on the host: {code} {out}")
for n in "abc":
    wait(f"{n}'s ear and eye", lambda: (lambda s: s["ears"][0]["sense"] and s["eyes"][0]["sense"])(body(n)))
marks = {n: last_id(f"body_{n}_events") for n in "abc"}

# --- a and b in the tavern, c in the square --------------------------------
for n, loc in (("a", "tavern"), ("b", "tavern"), ("c", "square")):
    code, out = occupy(n, loc)
    check(code == 201 and out["location"] == loc, f"PUT /occupants/{n}: in the {loc}")
code, out = occupy("a", "tavern")
check(code == 200, "the same PUT again: 200")
loc = get(f"{S}/locations/tavern")
check(loc["occupants"] == ["a", "b"] and [s["name"] for s in loc["sources"]] == ["bard", "painting"],
      "GET /locations/tavern: the bard, the painting, a and b there")
code, _ = occupy("c", "attic")
check(code == 400, "an unknown location is 400")

A, B, C = body("a"), body("b"), body("c")
check(A["mouth"]["targets"] == {"b": B["ears"][0]["audio_in"]} and B["mouth"]["targets"] == {"a": A["ears"][0]["audio_in"]},
      "a and b paired: each mouth in the other's ear")
check(C["mouth"]["targets"] == {} and "c" not in A["mouth"]["targets"], "c in the square is paired with nobody")

# --- what is there, taken in on coming in ----------------------------------
es = wait("a to hear the bard and see the painting", lambda: (lambda es: es if speech_from(es, "urn:space:tavern:bard:", BARD)
          and seen(es, PAINTING) else None)(entries_after("a", marks["a"])), seconds=60)
print("a heard:", speech_from(es, "urn:space:tavern:bard:")[0]["data"])
check(True, "a's stream: the bard's words, a speech recognition from urn:space:tavern:bard:")
painted = seen(es, PAINTING)
check(painted[0]["data"].get("source") == "urn:space:tavern:painting:",
      "a's stream: the painting, a sight recognition, input_type description, from urn:space:tavern:painting: (UNIT-147)")
wait("a to see b come in", lambda: seen(entries_after("a", marks["a"]), DESC["b"]), seconds=30)
check(seen(entries_after("a", marks["a"]), DESC["b"])[0]["data"].get("source") == "urn:space:tavern:body:b:",
      "a, there before, sees b come in: b's description on a's eye, from urn:space:tavern:body:b:")
wait("b to see a there", lambda: seen(entries_after("b", marks["b"]), DESC["a"]), seconds=30)
check(True, "b sees a there")
time.sleep(2)
ces = entries_after("c", marks["c"])
check(not speech_from(ces, "urn:space:tavern:bard:") and not seen(ces, PAINTING) and not seen(ces, DESC["a"]),
      "c in the square takes in nothing of the tavern")

# --- a and b hear each other, c does not -----------------------------------
SAID = "hello, who is there?"
out = tool(f"{H}/bodies/a/mcp", "speak_aloud", {"text": SAID})
check(out["listeners"] == 1 and out["spoken"] == SAID, "a says it aloud, to one listener")
e = wait("b to hear a", lambda: heard(entries_after("b", marks["b"]), SAID), seconds=90)
check(e["data"].get("source") == voice(A["id"]), f"b heard a, through hearing's real STT: {e['data']['text']!r}")
time.sleep(3)
check(not heard(entries_after("c", marks["c"]), SAID), "c in the square did not")

# --- b looks around with its ear -------------------------------------------
before = last_id("body_b_events")
out = tool(f"{H}/bodies/b/mcp", "look_around", {"organs": ["ear"]})
check(out["asked"] == ["ear"], "b's look_around(ear) asks its ear")
wait("the bard again on b's ear", lambda: speech_from(entries_after("b", before), "urn:space:tavern:bard:", BARD), seconds=30)
time.sleep(2)
check(not seen(entries_after("b", before), PAINTING), "the look_around is answered on the ear only: nothing on the eye")

# --- b moves out to the square ---------------------------------------------
before = {n: last_id(f"body_{n}_events") for n in "abc"}
code, out = occupy("b", "square")
check(code == 200 and out["location"] == "square", "b moves to the square")
A, B, C = body("a"), body("b"), body("c")
check(A["mouth"]["targets"] == {} and "a" not in B["mouth"]["targets"], "moving out unpairs a and b")
check(B["mouth"]["targets"] == {"c": C["ears"][0]["audio_in"]} and C["mouth"]["targets"] == {"b": B["ears"][0]["audio_in"]},
      "b and c paired in the square")
wait("c to see b come in", lambda: seen(entries_after("c", before["c"]), DESC["b"]), seconds=30)
wait("b to see c there", lambda: seen(entries_after("b", before["b"]), DESC["c"]), seconds=30)
check(True, "in the square b and c see each other")
out = tool(f"{H}/bodies/a/mcp", "speak_aloud", {"text": "anyone?"})
check(out["listeners"] == 0, "a, alone in the tavern, speaks to nobody")

# --- c made anew on its host: paired again without a PUT --------------------
before = {n: last_id(f"body_{n}_events") for n in "abc"}
code, out = send("PUT", f"{H}/bodies/c", {"description": DESC["c"] + ", made anew", "senses": ["hearing", "sight"],
                                          "voice": "piper_lessac", "language": "en"})
check(code == 200, "c made anew on its host (another spec), no PUT to space")
wait("c paired again", lambda: (lambda b, c: c["mouth"]["targets"].get("b") == b["ears"][0]["audio_in"]
     and b["mouth"]["targets"].get("c") == c["ears"][0]["audio_in"])(body("b"), body("c")), seconds=30)
check(True, "space read body.made: c's new mouth paired with b's ear, b's mouth with c's ear")
wait("b to see c anew", lambda: seen(entries_after("b", before["b"]), DESC["c"] + ", made anew"), seconds=30)
check(True, "b sees c as it is now")

# --- space_events ----------------------------------------------------------
got = moves(space0)
print("space_events:", got)
check(got == ["space.entered a", "space.entered b", "space.entered c", "space.left b", "space.entered b"],
      "space.entered / space.left for every move, and only for moves")
ev = r.command("XREVRANGE", "space_events", "+", "-", "COUNT", "1")[0][1]
ev = dict(zip(ev[::2], ev[1::2]))
check(ev["ce_source"] == "/space" and '"location":"square"' in ev["data"].replace(" ", ""),
      "an event is a CloudEvent from /space, {body, location}")

marks = ",".join(f"{n}={last_id(f'body_{n}_events')}" for n in "abc") + ",space=" + last_id("space_events")
r.command("SET", "space-showcase:restart", marks)
print("PASS: phase one; now restart space and run demo.sh restarted")
EOF
