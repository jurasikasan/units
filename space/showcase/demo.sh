#!/bin/sh
# The application on top of space. Phase one (demo.sh):
#   - three bodies made on the host, each with an ear, an eye and a mouth;
#   - a and b put in the tavern, c in the square: a and b hear each other
#     (paired, real STT), c does not; b hears a from urn:body:a:, the source it
#     sees a by (UNIT-277), and so c made anew, and b after space's restart;
#   - coming into the tavern, a's stream gets the bard's words as a speech
#     recognition from urn:space:tavern:bard:, and the painting as a sight
#     recognition (input_type description); a, there before, sees b come in;
#   - b looks around with its ear: the bard again on b's ear, nothing on its eye;
#   - b moves out to the square: unpaired from a, paired with c, c sees it;
#   - c is made anew on its host (another spec): paired again without a PUT,
#     and b sees it as it is now;
#   - space.entered / space.left on space_events for every move;
#   - UNIT-275: the tavern is not taken away from under a and b; an empty
#     attic is, and is still gone after the restart;
#   - UNIT-155: a spec with both appearance and description is bad_spec; b's
#     description-only spec comes back as one text part; olaf is made with an
#     appearance of words and a picture and comes into the tavern: a, there,
#     sees him as one observation from urn:body:olaf: — his
#     picture (input_type frame) described by his words, no vision model
#     asked (UNIT-158) and no separate description; so does d, a newcomer
#     after him, and a's look_around(eye) shows him so again;
#   - UNIT-263, UNIT-264: olaf goes out to the square, seen there by b from the
#     same urn:body:olaf:, a who stays seeing that he has left, and comes back: a sees him on another visit, and a
#     look_around after it on the same one;
#   - UNIT-284: b goes on foot through the square's arch into the tavern, and
#     hearing follows: a there hears it, c left in the square does not; and back.
# Phase two (demo.sh restarted), after space is restarted: what is there is
# sent again to every occupant's every perceiving organ, no move is told,
# and the pairings stand.
set -eu
exec python3 -u - "$@" <<'EOF'
import json, sys, time
sys.path.insert(0, "/")
from lib import Redis, check, get, heard, send, tool, wait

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


def frame_from(es, source):
    """sight observations opened by a single frame from source: the picture reached sight."""
    return [e for e in es if e["ce_type"] == "sightrecog.start-of-input"
            and e["data"].get("input_type") == "frame" and e["data"].get("source") == source]


def described_frame(es, source, text):
    """a frame from source whose description is its sender's words: one observation, no vision call (UNIT-158)."""
    return [e for e in es if e["ce_type"] == "sightrecog.recognition-complete"
            and e["data"].get("input_type") == "frame" and e["data"].get("source") == source
            and e["data"].get("text") == text and e["data"].get("completion_cause") == "success"]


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
    check([e["to"] for e in get(f"{S}/locations/square")["exits"]] == ["tavern"], "and the square's exit (UNIT-284)")
    check([l["name"] for l in get(f"{S}/locations")] == ["square", "tavern"],
          "the attic taken away before the restart is still gone (UNIT-275)")
    wait("a to take the tavern in again", lambda: (lambda es: es if speech_from(es, "urn:space:tavern:bard:", BARD)
             and seen(es, PAINTING) else None)(entries_after("a", marks["a"])), seconds=60)
    check(True, "restarted, space sent what is there to a's ear and eye again: the bard and the painting")
    wait("b to see c again", lambda: seen(entries_after("b", marks["b"]), DESC["c"] + ", made anew"), seconds=60)
    wait("c to see b again", lambda: seen(entries_after("c", marks["c"]), DESC["b"]), seconds=60)
    check(True, "and to every occupant's eye what is there: b sees c, c sees b")
    check(moves(marks["space"]) == [], "a restart tells no move on space_events")
    check(body("b")["mouth"]["targets"].get("c") == body("c")["ears"][0]["audio_in"]
          and not body("a")["mouth"]["targets"], "the pairings stand: b with c, a with nobody")
    mark = last_id("body_c_events")
    SAID = "good morning, my old friend"
    tool(f"{H}/bodies/b/mcp", "speak_aloud", {"text": SAID})
    e = wait("c to hear b", lambda: heard(entries_after("c", mark), SAID), seconds=90)
    check(e["data"].get("source") == "urn:body:b:", "space restarted, b's voice is b's still: urn:body:b: (UNIT-277)")
    print("PASS: space restarted")
    sys.exit(0)

space0 = last_id("space_events")

# --- three bodies on the host, each an ear, an eye and a mouth -------------
for n in "abc":
    code, out = send("PUT", f"{H}/bodies/{n}", {"description": DESC[n], "senses": ["hearing", "sight"],
                                               "voice": "piper_ljspeech", "language": "en"})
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

# --- UNIT-275: a location taken away, never from under somebody -------------
code, out = send("DELETE", f"{S}/locations/tavern")
check(code == 409 and "in it: a, b" in out, f"the tavern is not taken away from under a and b: {code} {out.strip()}")
code, _ = send("PUT", f"{S}/locations/attic", {"title": "Attic"})
check(code == 201 and send("DELETE", f"{S}/locations/attic")[0] == 204, "an empty attic, made and taken away")
check(send("GET", f"{S}/locations/attic")[0] == 404 and send("DELETE", f"{S}/locations/attic")[0] == 404
      and occupy("c", "attic")[0] == 400, "it is gone, and nobody can come into it")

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
check(seen(entries_after("a", marks["a"]), DESC["b"])[0]["data"].get("source") == "urn:body:b:",
      "a, there before, sees b come in: b's description on a's eye, from urn:body:b:")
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
check(e["data"].get("source") == "urn:body:a:", f"b heard a, through hearing's real STT: {e['data']['text']!r}")
check(seen(entries_after("b", marks["b"]), DESC["a"])[0]["data"]["source"] == e["data"]["source"],
      "from urn:body:a:, its first phrase, the source b sees a by: one who is seen and heard is one (UNIT-277)")
started = [s for s in entries_after("b", marks["b"]) if s["ce_type"] == "speechrecog.start-of-input"
           and s["data"]["request_id"] == e["data"]["request_id"]]
check(started and started[0]["data"]["source"] == "urn:body:a:", "and so from the moment a began to speak")
time.sleep(3)
check(not heard(entries_after("c", marks["c"]), SAID), "c in the square did not")

# --- b looks around with its ear -------------------------------------------
before = last_id("body_b_events")
out = tool(f"{H}/bodies/b/mcp", "look_around", {"organs": ["ear"]})
check(out["asked"] == ["ear"], "b's look_around(ear) asks its ear")
es = wait("the bard again on b's ear", lambda: speech_from(entries_after("b", before), "urn:space:tavern:bard:", BARD), seconds=30)
check(es[0]["data"].get("is_state") is True, "told as a state (is_state, UNIT-258): a mind takes it, unchanged, for nothing new")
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
                                          "voice": "piper_ljspeech", "language": "en"})
check(code == 200, "c made anew on its host (another spec), no PUT to space")
wait("c paired again", lambda: (lambda b, c: c["mouth"]["targets"].get("b") == b["ears"][0]["audio_in"]
     and b["mouth"]["targets"].get("c") == c["ears"][0]["audio_in"])(body("b"), body("c")), seconds=30)
check(True, "space read body.made: c's new mouth paired with b's ear, b's mouth with c's ear")
wait("b to see c anew", lambda: seen(entries_after("b", before["b"]), DESC["c"] + ", made anew"), seconds=30)
check(True, "b sees c as it is now")
before["b"] = last_id("body_b_events")
SAID = "the weather is very nice today"
tool(f"{H}/bodies/c/mcp", "speak_aloud", {"text": SAID})
e = wait("b to hear c", lambda: heard(entries_after("b", before["b"]), SAID), seconds=90)
check(e["data"].get("source") == "urn:body:c:", "and hears it, made anew, from urn:body:c:")

# --- space_events ----------------------------------------------------------
got = moves(space0)
print("space_events:", got)
check(got == ["space.entered a", "space.entered b", "space.entered c", "space.left b", "space.entered b"],
      "space.entered / space.left for every move, and only for moves")
ev = r.command("XREVRANGE", "space_events", "+", "-", "COUNT", "1")[0][1]
ev = dict(zip(ev[::2], ev[1::2]))
check(ev["ce_source"] == "/space" and '"location":"square"' in ev["data"].replace(" ", ""),
      "an event is a CloudEvent from /space, {body, location}")

# --- UNIT-155: appearance, words and a picture, shown as a source is -------
code, out = send("PUT", f"{H}/bodies/x", {"description": "a ghost", "appearance": [{"type": "text", "text": "a ghost"}],
                                          "senses": ["sight"]})
check(code == 400 and "bad_spec" in str(out), "a spec with both appearance and description is bad_spec")
check(body("b").get("appearance") == [{"type": "text", "text": DESC["b"]}] and "description" not in body("b"),
      "b's description-only spec: its appearance is one text part")
OLAF_WORDS = "a broad-shouldered man with a red beard, his cloak drying by the fire"
OLAF = [{"type": "text", "text": OLAF_WORDS},
        {"type": "image_url", "image_url": {"url": "data:image/jpeg;base64,/9j/2wCEAA0JCgsKCA0LCgsODg0PEyAVExISEyccHhcgLikxMC4pLSwzOko+MzZGNywtQFdBRkxOUlNSMj5aYVpQYEpRUk8BDg4OExETJhUVJk81LTVPT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT09PT//AABEIACAAIAMBIgACEQEDEQH/xAGiAAABBQEBAQEBAQAAAAAAAAAAAQIDBAUGBwgJCgsQAAIBAwMCBAMFBQQEAAABfQECAwAEEQUSITFBBhNRYQcicRQygZGhCCNCscEVUtHwJDNicoIJChYXGBkaJSYnKCkqNDU2Nzg5OkNERUZHSElKU1RVVldYWVpjZGVmZ2hpanN0dXZ3eHl6g4SFhoeIiYqSk5SVlpeYmZqio6Slpqeoqaqys7S1tre4ubrCw8TFxsfIycrS09TV1tfY2drh4uPk5ebn6Onq8fLz9PX29/j5+gEAAwEBAQEBAQEBAQAAAAAAAAECAwQFBgcICQoLEQACAQIEBAMEBwUEBAABAncAAQIDEQQFITEGEkFRB2FxEyIygQgUQpGhscEJIzNS8BVictEKFiQ04SXxFxgZGiYnKCkqNTY3ODk6Q0RFRkdISUpTVFVWV1hZWmNkZWZnaGlqc3R1dnd4eXqCg4SFhoeIiYqSk5SVlpeYmZqio6Slpqeoqaqys7S1tre4ubrCw8TFxsfIycrS09TV1tfY2dri4+Tl5ufo6ery8/T19vf4+fr/2gAMAwEAAhEDEQA/AOMpyRvI21FLH2ptaumhBbZX7xPzVz1J8qudtCl7WfLczZYpImxIhU/zplbN6ENq+/oBkH37VjUU586uPEUVSlZMKkhnkgbdG2M9R2NR0VbV9GYJuLuiae5ln++eB0UdKhoooSS0Q5Scnds//9k="}}]
OLAF_SRC = "urn:body:olaf:"
for n in ("olaf", "d"):  # eyes only: no ear, no mouth, so the pairings above stand
    spec = {"appearance": OLAF, "senses": ["sight"]} if n == "olaf" else {"description": "a girl with a basket", "senses": ["sight"]}
    code, out = send("PUT", f"{H}/bodies/{n}", spec)
    check(code in (200, 201), f"body {n} made: {code} {out}")
    wait(f"{n}'s eye", lambda: body(n)["eyes"][0]["sense"])
check(body("olaf")["appearance"] == OLAF, "GET /bodies/olaf carries his appearance as given: words and a picture")
before = {n: last_id(f"body_{n}_events") for n in ("a", "d")}
code, _ = occupy("olaf", "tavern")
check(code == 201, "olaf comes into the tavern")
es = wait("a to see olaf come in: his picture described by his words", lambda: (lambda es: es
          if described_frame(es, OLAF_SRC, OLAF_WORDS) and frame_from(es, OLAF_SRC) else None)(entries_after("a", before["a"])),
          seconds=60)
print("olaf on a's sight:", {k: v for k, v in described_frame(es, OLAF_SRC, OLAF_WORDS)[0]["data"].items() if k != "clock"})
check(described_frame(es, OLAF_SRC, OLAF_WORDS)[0]["data"].get("is_state") is True, "what he looks like is a state too (UNIT-258)")
check(True, "a, there before, sees olaf as one observation: his picture (input_type frame) with his words as its "
      "description, from urn:body:olaf: (frame_error expected: no artifact_store here)")
check(not [e for e in seen(es, OLAF_WORDS) if e["data"].get("source") == OLAF_SRC],
      "and his words do not come again as a separate description (UNIT-158)")
code, _ = occupy("d", "tavern")
check(code == 201, "d comes into the tavern after olaf")
es = wait("d, a newcomer, to see olaf there", lambda: (lambda es: es if described_frame(es, OLAF_SRC, OLAF_WORDS)
          else None)(entries_after("d", before["d"])), seconds=60)
check(True, "d, a newcomer, takes olaf in with what is there: his picture described by his words, from urn:body:olaf:")
before = last_id("body_a_events")
out = tool(f"{H}/bodies/a/mcp", "look_around", {"organs": ["eye"]})
check(out["asked"] == ["eye"], "a's look_around(eye) asks its eye")
es = wait("olaf again on a's eye", lambda: (lambda es: es if described_frame(es, OLAF_SRC, OLAF_WORDS)
          else None)(entries_after("a", before)), seconds=30)
check(True, "a looks around: olaf's picture with his words again from urn:body:olaf: "
      "(a frame asked again is seen again, UNIT-154)")

# --- UNIT-263, UNIT-264: he goes and comes back, the same source, another visit
def visit(e):
    return e["data"].get("visit")
first = visit(described_frame(es, OLAF_SRC, OLAF_WORDS)[0])
before_ = {n: last_id(f"body_{n}_events") for n in "abc"}
code, _ = occupy("olaf", "square")
check(code == 200, "olaf goes out to the square")
met = wait("b to see olaf in the square", lambda: described_frame(entries_after("b", before_["b"]), OLAF_SRC, OLAF_WORDS), seconds=60)
check(True, "b in the square sees him from the same source, urn:body:olaf:")
gone = wait("a to see olaf leave", lambda: [e for e in seen(entries_after("a", before_["a"]), "has left")
            if e["data"].get("source") == OLAF_SRC], seconds=30)
check(len(gone) == 1 and "is_state" not in gone[0]["data"] and "visit" not in gone[0]["data"],
      "a, who stays, sees once that he has left, from urn:body:olaf:, an occurrence (UNIT-265)")
check(not seen(entries_after("b", before_["b"]), "has left"), "b, where he came to, is told of no leaving")
code, _ = occupy("olaf", "tavern")
check(code == 200, "and comes back")
back = wait("a to see olaf back", lambda: described_frame(entries_after("a", before_["a"]), OLAF_SRC, OLAF_WORDS), seconds=60)
check(first and visit(back[0]) and visit(back[0]) != first, "a sees him back, looking the same: another visit, so no repeat to a mind")
before = last_id("body_a_events")
tool(f"{H}/bodies/a/mcp", "look_around", {"organs": ["eye"]})
again = wait("olaf on a's eye once more", lambda: described_frame(entries_after("a", before), OLAF_SRC, OLAF_WORDS), seconds=30)
check(visit(again[0]) == visit(back[0]), "a looks around: the same visit, a repeat")

# --- UNIT-284: on foot, and hearing follows ---------------------------------
for loc, name, to in (("square", "arch", "tavern"), ("tavern", "door", "square")):
    was = get(f"{S}/locations/{loc}")
    code, _ = send("PUT", f"{S}/locations/{loc}", {"title": was["title"], "sources": was["sources"], "exits": [
        {"name": name, "to": to, "appearance": [{"type": "text", "text": f"the way to the {to}"}]}]})
    check(code == 200, f"the {loc}'s {name} leads to the {to}")
before = {n: last_id(f"body_{n}_events") for n in "abc"}
tool(f"{H}/bodies/b/mcp", "go", {"exit": "arch"})
wait("b in the tavern", lambda: get(f"{S}/occupants/b")["location"] == "tavern", seconds=30)
wait("b to hear the bard", lambda: speech_from(entries_after("b", before["b"]), "urn:space:tavern:bard:", BARD), seconds=60)
wait("a to see b come", lambda: seen(entries_after("a", before["a"]), "comes in by door"), seconds=30)
wait("c to see b go", lambda: seen(entries_after("c", before["c"]), "leaves by arch"), seconds=30)
check(body("b")["mouth"]["targets"] == {"a": body("a")["ears"][0]["audio_in"]} and body("c")["mouth"]["targets"] == {},
      "b went through the arch: paired with a, and no more with c")
SAID = "I have come through the arch"
out = tool(f"{H}/bodies/b/mcp", "speak_aloud", {"text": SAID})
wait("a to hear b", lambda: heard(entries_after("a", before["a"]), SAID), seconds=90)
time.sleep(3)
check(out["listeners"] == 1 and not heard(entries_after("c", before["c"]), SAID), "a hears b, c in the square does not")
tool(f"{H}/bodies/b/mcp", "go", {"exit": "door"})
wait("b back in the square", lambda: get(f"{S}/occupants/b")["location"] == "square", seconds=30)
wait("b paired with c", lambda: body("b")["mouth"]["targets"] == {"c": body("c")["ears"][0]["audio_in"]}, seconds=30)
wait("a to see b go", lambda: seen(entries_after("a", before["a"]), "leaves by door"), seconds=30)
check(True, "and back through the door")

marks = ",".join(f"{n}={last_id(f'body_{n}_events')}" for n in "abc") + ",space=" + last_id("space_events")
r.command("SET", "space-showcase:restart", marks)
print("PASS: phase one; now restart space and run demo.sh restarted")
EOF
