#!/bin/sh
# "Nowhere", step one: the demo is A's head, and space. It checks:
#   - GET /body of each body: its id, its appearance (A's given as content
#     parts, B's as a description read as one text part), and an ear — the
#     body's own organ, a hearing session behind it;
#   - playing space, it pairs each mouth with the other's ear;
#   - A's speak_aloud("hello, who is there?") over MCP answers what was
#     spoken, to one listener;
#   - B heard it: B's stream carries a speechrecog.recognition-complete with
#     those words, from /bodies/b/hearing, about B;
#   - A's stream records the act (body.act-complete, speak_aloud, the text
#     and what was spoken), and carries no recognition: A did not hear
#     itself, and B's perception is not A's;
#   - B's percept names its source: A's voice, the SSRC of A's mouth;
#   - the demo, a device attached to B's ear (UNIT-288), gets the sound itself:
#     A's voice, as many packets as B's hearing got, and none while the ear
#     is closed;
#   - B's ear closed, A's next words are not heard; open again, they are;
#   - B's ear's ready bus: words already heard (SenML) come out as B's
#     recognition through hearing, the sender named;
#   - a head outside sees the same over HTTP: GET /bodies/<name>/events
#     from the start carries B's percept and A's act, as CloudEvents;
#   - each body's stream tells its life: body.made with its organs, then its
#     ear's sense attached (UNIT-145), naming the session (UNIT-223), which
#     GET …/organs names too;
#   - B looks around (UNIT-144): the act answers at once with the organs
#     asked; the demo, playing space, sees it on B's stream and sends what is
#     there to B's ear, and B hears it, its source named;
#   - a phrase that grows (UNIT-242): handed on in pieces under one
#     _meta.phrase id, it is one act, its first sentence out before its
#     last piece, and B hears it;
#   - silence is heard: past hearing's idle timeout the ears stay put and
#     no session-closed is published.
set -eu
exec python3 -u - <<'EOF'
import sys
sys.path.insert(0, "/")
import json
from lib import Redis, acts, check, ear, get, heard, pair, send, sse, tool, voice, wait

A, B = "http://body_a:8080", "http://body_b:8080"
SAID = "hello, who is there?"

a = wait("A's ear", lambda: ear(A + "/body"))
b = wait("B's ear", lambda: ear(B + "/body"))
print("A:", a)
print("B:", b)
check(a["name"] == "a" and a.get("appearance") == [{"type": "text", "text": "a tall woman in a grey coat, holding an umbrella"}]
      and "description" not in a, "A shows its appearance, content parts from BODY_APPEARANCE")
check(b["name"] == "b" and b.get("appearance") == [{"type": "text", "text": "a small man in a yellow raincoat"}],
      "B's BODY_DESCRIPTION is read as one text part of its appearance (UNIT-155)")
check(all(":" in x["ears"][0]["audio_in"] for x in (a, b))
      and a["ears"][0]["audio_in"] != b["ears"][0]["audio_in"], "each has an ear of its own")
check(a["ears"][0]["audio_in"].startswith("body_a:") and b["ears"][0]["audio_in"].startswith("body_b:"),
      "an ear is the body's own organ, not its hearing session")

out = tool(A + "/mcp", "speak_aloud", {"text": "is anyone there?"})
check(out["listeners"] == 0 and out["spoken"] == "", "A's mouth paired with nobody: nothing said")
pair(A, "a", "b", b["ears"][0]["audio_in"])
pair(B, "b", "a", a["ears"][0]["audio_in"])

# A device listening at B's ear: a socket of the demo's.
import socket, threading
dev = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
dev.bind(("0.0.0.0", 47000))
at_tap = []
threading.Thread(target=lambda: [at_tap.append(dev.recv(65536)) for _ in iter(int, 1)], daemon=True).start()
me = socket.gethostbyname(socket.gethostname()) + ":47000"
code, out = send("PUT", B + "/bodies/b/ear/taps/demo", {"to": me})
check(code == 201 and get(B + "/body")["ears"][0]["taps"]["demo"]["to"] == me, f"a device is attached to B's ear: {out['taps']}")

out = tool(A + "/mcp", "speak_aloud", {"text": SAID})
print("speak_aloud:", out)
check(out["listeners"] == 1 and out["spoken"] == SAID and out["completion_cause"] == "normal",
      "A's speak_aloud answers what was spoken, to one listener")

r = Redis()
e = wait("B to hear A", lambda: heard(r.entries("body_b_events"), SAID), seconds=60)
print("B heard:", e["data"])
check(e["ce_source"] == "/bodies/b/hearing" and e["ce_subject"] == b["id"],
      "B's stream carries the words, from B's hearing, about B")
src = e["data"].get("source", "")
check(src == voice(a["id"]), f"B's percept names its source, A's voice (the SSRC of A's mouth): {src!r}")

passed = get(B + "/bodies/b/organs")["ear"]["counts"]["out"]
check(len(at_tap) == passed and {p[8:12].hex() for p in at_tap} == {voice(a["id"])} and len({len(p) for p in at_tap}) == 1,
      f"the device at B's ear got A's voice, every packet hearing got: {len(at_tap)} of {passed}, {passed * 0.02:.1f} s of sound")

mine = r.entries("body_a_events")
done = [x for x in acts(mine, "speak_aloud") if x["data"]["args"]["text"] == SAID]
check(len(done) == 1 and done[0]["data"]["args"]["text"] == SAID
      and done[0]["data"]["result"]["spoken"] == SAID and done[0]["ce_subject"] == a["id"],
      "A's stream records the act")
check(not [x for x in mine if x["ce_type"].startswith("speechrecog.recognition")],
      "A's stream has no recognition: A did not hear itself, and B's perception is not A's")

seen = sse(B + "/bodies/b/events?from=0", lambda es: any(x["event"]["id"] == e["ce_id"] for x in es))
p = next(x for x in seen if x["event"]["id"] == e["ce_id"])
print("B's percept over HTTP:", p)
check(p["event"]["type"] == "speechrecog.recognition-complete" and p["event"]["source"] == "/bodies/b/hearing"
      and p["event"]["subject"] == b["id"] and p["event"]["data"]["text"] == e["data"]["text"],
      "a head outside sees B's percept on GET /bodies/b/events, as a CloudEvent")
seen = sse(A + "/bodies/a/events?from=0", lambda es: any(x["event"]["id"] == done[0]["ce_id"] for x in es))
act = next(x for x in seen if x["event"]["id"] == done[0]["ce_id"])
check(act["event"]["type"] == "body.act-complete" and act["event"]["data"]["tool"] == "speak_aloud"
      and act["event"]["source"] == "/bodies/a",
      "a head outside sees A's act on GET /bodies/a/events")

# B's ear closed: A's words do not get through; open again, they do.
import time
check(send("PUT", B + "/bodies/b/ear", {"open": False})[0] == 200, "B's ear closed")
CLOSED, AGAIN = "can you hear me now?", "the weather is lovely today, is it not?"
tool(A + "/mcp", "speak_aloud", {"text": CLOSED})
time.sleep(8)
check(not heard(r.entries("body_b_events"), CLOSED), "B's ear closed: A's words are not heard")
check(len(at_tap) == passed, "nor by the device at it")
check(get(B + "/bodies/b/organs")["ear"]["counts"]["dropped_closed"] > 0, "B's closed ear counted what it dropped")
check(send("PUT", B + "/bodies/b/ear", {"open": True})[0] == 200, "B's ear open again")
tool(A + "/mcp", "speak_aloud", {"text": AGAIN})
wait("B to hear A again", lambda: heard(r.entries("body_b_events"), AGAIN), seconds=60)
check(len(at_tap) > passed, "and the device at it")
check(send("DELETE", B + "/bodies/b/ear/taps/demo")[0] == 204 and get(B + "/body")["ears"] == b["ears"],
      "the device taken off, B's ear is as it was")
check([x["ce_type"] for x in r.entries("body_b_events") if x["ce_type"].startswith("body.organ-")]
      == ["body.organ-paired", "body.organ-tapped", "body.organ-closed", "body.organ-opened", "body.organ-untapped"], "B's stream records its organs' acts")

# A phrase that grows (UNIT-242): A's head hands its words on a few characters
# at a time, as a model writes them, under one _meta.phrase id. One act, one
# speak at speaking; the first sentence is out (its speech-marker) before the
# last piece is handed on, and B hears it.
GROWN = "the train to the city leaves at nine. please be on time, it will not wait."
bits = [GROWN[i:i + 6] for i in range(0, len(GROWN), 6)]
first = tool(A + "/mcp", "speak_aloud", {"text": bits[0]}, meta={"phrase": {"id": "grow-1", "more": True}})
check(first.get("open") is True,
      f"a phrase's first piece is answered at once, open: {first}")
for bit in bits[1:]:
    time.sleep(0.25)
    tool(A + "/mcp", "speak_aloud", {"text": bit}, meta={"phrase": {"id": "grow-1", "more": True}})
sec, usec = r.command("TIME")
last_ms = int(sec) * 1000 + int(usec) // 1000
out = tool(A + "/mcp", "speak_aloud", {"text": ""}, meta={"phrase": {"id": "grow-1"}})
print("the phrase that grew:", out)
check(out["spoken"] == GROWN and out["completion_cause"] == "normal" and out["listeners"] == 1,
      "the closing piece answers the whole phrase, spoken, to one listener")
grown = [x for x in acts(r.entries("body_a_events"), "speak_aloud") if x["data"]["args"]["text"] == GROWN]
check(len(grown) == 1 and grown[0]["data"]["result"]["spoken"] == GROWN, "A's stream records it as one act, its text whole")
marks = []
for eid, fields in r.command("XRANGE", "speech_events", "-", "+") or []:
    f = dict(zip(fields[::2], fields[1::2]))
    d = json.loads(f.get("data") or "null") or {}
    if f.get("ce_type") == "speechsynth.speech-marker" and d.get("text", "").startswith("the train"):
        marks.append(int(eid.split("-")[0]))
check(marks and marks[0] < last_ms,
      f"its first sentence went out before the last piece was handed on ({marks[:1]} < {last_ms})")
wait("B to hear the phrase that grew", lambda: heard(r.entries("body_b_events"), GROWN), seconds=60)

# The ready bus: words already heard go through B's ear to hearing, and come
# back as B's recognition, the sender named.
LINE = "this came in already worded"
code, _ = send("POST", B + "/bodies/b/ear/in", [{"bn": "urn:dev:line7:", "n": "speech", "vs": LINE}])
check(code == 202, "B's ear takes words already heard")
w = wait("B's worded percept", lambda: heard(r.entries("body_b_events"), LINE, at_least=1.0), seconds=20)
check(w["ce_source"] == "/bodies/b/hearing" and w["data"]["source"] == "urn:dev:line7:",
      "words already heard are B's recognition through hearing, the sender named")

# A body's life on its stream (UNIT-145): space follows it from there.
for name, url, me in (("a", A, a), ("b", B, b)):
    life = [x for x in r.entries(f"body_{name}_events") if x["ce_type"] in ("body.made", "body.sense-attached")]
    check([x["ce_type"] for x in life[:2]] == ["body.made", "body.sense-attached"]
          and life[0]["data"]["anew"] is False and life[0]["data"]["body"]["ears"][0]["audio_in"] == me["ears"][0]["audio_in"]
          and {k: v for k, v in life[1]["data"].items() if k != "session_id"} == {"organ": "ear", "sense": "hearing"},
          f"{name}'s stream tells it was made, with its ear, then its ear's sense attached")
    # UNIT-223: which session, before anything is heard: the one behind the ear now,
    # the one whose events the body republishes as its hearing.
    sid = life[1]["data"].get("session_id")
    mine = [x for x in r.entries(f"body_{name}_events") if x["ce_source"] == f"/bodies/{name}/hearing"]
    check(sid and get(f"{url}/bodies/{name}/organs")["ear"].get("session") == sid
          and all(x["data"].get("session_id") == sid for x in mine),
          f"{name}'s ear's session is named: {sid}, the same in …/organs and in its hearing's events")

# Looking around (UNIT-144) is an act; space answers it with what is there.
out = tool(B + "/mcp", "look_around", {})
check(out == {"asked": ["ear"]}, f"B's look_around answers at once with the organs asked: {out}")
looked = wait("B's look_around on its stream", lambda: acts(r.entries("body_b_events"), "look_around"))
check(looked[0]["data"]["args"] == {"organs": ["ear"]}, "the act names the organs asked")
RAIN = "rain drums on the roof"
for organ in looked[0]["data"]["args"]["organs"]:  # the demo plays space: what is there, to each organ asked
    send("POST", f"{B}/bodies/b/{organ}/in", [{"bn": "urn:space:nowhere:rain:", "n": "speech", "vs": RAIN}])
w = wait("B to take in what is around", lambda: heard(r.entries("body_b_events"), RAIN, at_least=1.0), seconds=20)
check(w["data"]["source"] == "urn:space:nowhere:rain:" and w["ce_time"] > looked[0]["ce_time"],
      "what space sent on B's look_around comes back as B's percept, after the act, its source named")

# Silence is heard (UNIT-131): past hearing's idle timeout (10 s here) the
# ears stay where they were and nobody's stream says a session closed.
time.sleep(15)
check(get(A + "/body")["ears"] == a["ears"] and get(B + "/body")["ears"] == b["ears"],
      "after a silence longer than hearing's idle timeout each ear is where it was")
check(not [x for k in ("body_a_events", "body_b_events") for x in r.entries(k)
           if x["ce_type"] == "speechrecog.session-closed"], "no ear closed in the silence")

print("PASS")
EOF
