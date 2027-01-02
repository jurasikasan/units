#!/bin/sh
# "Nowhere", step three: the application makes the bodies and the brains
# through the hosts' APIs and lets them go at the end. It checks:
#   - PUT /bodies/a and /bodies/b make them (201, their addresses): a with
#     an appearance of words and a picture, b with only a description, which
#     comes back as one text part; a spec with both is refused, bad_spec
#     (UNIT-155); then,
#     playing space, it pairs each mouth with the other's ear; the same PUT again
#     changes nothing (200);
#   - PUT /brains/a and /brains/b make a brain behind each, by the body's
#     URL, with a policy: the scripted model, a and b; A is told who it is
#     (self), and its model gets that first, then the brain's own prompt;
#   - the conversation of step two happens: B answers, A answers, B answers,
#     A skips — each line heard by the other;
#   - after B's first line, PUT /brains/b/policy hands B to another model,
#     b2: B's next thought goes to b2, which recalls B's first line as its
#     act and so says the second — memory kept across the change;
#   - A, made with its hands and look_around denied, has its model offered
#     only speak_aloud and skip_turn, and a denied act called is refused; B's
#     model is offered all, and only the two once PUT /bodies/b/tools says so
#     on the living body (UNIT-255);
#   - DELETE lets every brain and body go; the lists are empty; each body's
#     stream tells it was made once and let go (UNIT-145).
set -eu
exec python3 -u - <<'PY'
import sys
sys.path.insert(0, "/")
from lib import Redis, acts, check, ear, get, heard, pair, send, tool, wait

BODIES, BRAINS, THREADS, MODEL = "http://bodies:8080", "http://brains:8080", "http://threads:8085", "http://fake_model:8000"
BRAIN_A, BRAIN_B = "00000000-0000-0000-0000-00000000a0a1", "00000000-0000-0000-0000-00000000b0b1"
OPENING = "hello, who is there?"
B_LINES = ["It is me, the man in the raincoat. Who are you?", "Nice to meet you, A."]
A_LINES = ["Hello, I am the one holding an umbrella."]
POLICY = {"model_url": MODEL + "/v1"}
SELF = {"a": "You are Ann, a tall woman in a grey coat, holding an umbrella. You speak English."}

PNG = "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=="
A_LOOKS = [{"type": "text", "text": "a tall woman in a grey coat, holding an umbrella"},
           {"type": "image_url", "image_url": {"url": PNG}}]
bodies = {
    "a": {"appearance": A_LOOKS, "senses": ["hearing"], "voice": "piper_ljspeech", "language": "en",
          "tools": {"deny": ["pick_up", "drop", "give", "go", "set_state", "fall_asleep", "look_around"]}},
    "b": {"description": "a small man in a yellow raincoat", "senses": ["hearing"],
          "voice": "piper_ljspeech", "language": "en"},
}
for name, spec in bodies.items():
    code, out = send("PUT", f"{BODIES}/bodies/{name}", spec)
    print(f"PUT /bodies/{name}:", code, out)
    check(code == 201 and out["mcp"] == f"/bodies/{name}/mcp" and out["events"] == f"/bodies/{name}/events",
          f"body {name} made, its addresses under /bodies/{name}/")
code, _ = send("PUT", f"{BODIES}/bodies/a", bodies["a"])
check(code == 200, "the same spec again changes nothing")
code, out = send("PUT", f"{BODIES}/bodies/c", {"description": "a cat", "appearance": [{"type": "text", "text": "a cat"}]})
print("PUT /bodies/c with both:", code, out)
check(code == 400 and "bad_spec" in str(out), "a spec with both appearance and description is bad_spec")
got_a, got_b = get(f"{BODIES}/bodies/a"), get(f"{BODIES}/bodies/b")
check(got_a.get("appearance") == A_LOOKS, "GET /bodies/a carries its appearance as given: words and a picture")
check(got_b.get("appearance") == [{"type": "text", "text": "a small man in a yellow raincoat"}] and "description" not in got_b,
      "b's description comes back as one text part of its appearance")
selves = {name: wait(f"{name}'s ear", lambda: ear(f"{BODIES}/bodies/{name}")) for name in bodies}
pair(BODIES, "a", "b", selves["b"]["ears"][0]["audio_in"])
pair(BODIES, "b", "a", selves["a"]["ears"][0]["audio_in"])

for name, subject in (("a", BRAIN_A), ("b", BRAIN_B)):
    spec = {"subject": subject, "body": f"{BODIES}/bodies/{name}", "policy": dict(POLICY, model=name)}
    if name in SELF:
        spec["self"] = SELF[name]
    code, out = send("PUT", f"{BRAINS}/brains/{name}", spec)
    print(f"PUT /brains/{name}:", code, out)
    check(code == 201 and out["subject"] == subject and out["policy"]["model"] == name,
          f"brain {name} made behind body {name}, its policy the model {name}")

print("A's head speaks once:", tool(BODIES + "/bodies/a/mcp", "speak_aloud", {"text": OPENING}))
r = Redis()

wait("B's first line", lambda: acts(r.entries("body_b_events"), "speak_aloud"), seconds=120)
code, out = send("PUT", f"{BRAINS}/brains/b/policy", dict(POLICY, model="b2"))
print("PUT /brains/b/policy:", code, out)
check(code == 200 and out["policy"]["model"] == "b2", "B's policy is now the model b2")
code, out = send("PUT", f"{BODIES}/bodies/b/tools", {"allow": ["speak_aloud", "skip_turn"]})
print("PUT /bodies/b/tools:", code, out)
check(code == 200 and out == {"allow": ["speak_aloud", "skip_turn"]}, "B is left its voice and skip_turn, its body the same")


def ended():
    last = heard(r.entries("body_a_events"), B_LINES[-1])
    if not last:
        return None
    return [x for x in acts(r.entries("body_a_events"), "skip_turn") if x["ce_time"] > last["ce_time"]]


wait("the conversation to end", ended, seconds=300)
on_a, on_b = r.entries("body_a_events"), r.entries("body_b_events")
for line in [OPENING] + A_LINES:
    check(heard(on_b, line) is not None, f"B heard A say {line!r}")
for line in B_LINES:
    check(heard(on_a, line) is not None, f"A heard B say {line!r}")
b_said = [x["data"]["args"]["text"] for x in acts(on_b, "speak_aloud")]
check(b_said == B_LINES, f"B said its lines in order, across the change of policy: {b_said}")

reqs = get(MODEL + "/requests")
by_a = [q for q in reqs if q["model"] == "a"]
check(by_a and all(q["system"].startswith(SELF["a"] + "\n\nYou are a mind") for q in by_a),
      "A's model is told who A is, then how a mind works: " + repr(by_a[0]["system"][:120] if by_a else None))
check(all(not q["system"].startswith("You are Ann") for q in reqs if q["model"] != "a"), "nobody else is told they are Ann")
by_b = [q for q in reqs if q["model"] == "b"]
by_b2 = [q for q in reqs if q["model"] == "b2"]
print("b's requests:", len(by_b), "b2's:", [(q["said"], q["last"]) for q in by_b2])
check(len(by_b) == 1, "the model b thought once, before the change")
check(by_b2 and by_b2[0]["said"] == 1 and by_b2[0]["tool_messages"],
      "b2's first thought recalled B's first line as its act: memory kept, only the policy changed")

TWO = ["skip_turn", "speak_aloud"]
check(all(q["tools"] == TWO for q in by_a), f"A's model was offered only what its body was left: {by_a[0]['tools']}")
check({"set_state", "look_around"} <= set(by_b[0]["tools"]), f"B's was offered all at first: {by_b[0]['tools']}")
check(all(q["tools"] == TWO for q in by_b2), f"and only the two since: {by_b2[0]['tools']}")
code, out = send("POST", f"{BODIES}/bodies/a/mcp", {"jsonrpc": "2.0", "id": 1, "method": "tools/call",
                 "params": {"name": "set_state", "arguments": {"text": "reading"}}},
                 {"Accept": "application/json, text/event-stream"})
print("A's set_state called all the same:", code, out)
check("unknown tool" in str(out) and not acts(r.entries("body_a_events"), "set_state"), "a denied act is refused, and is no act")

thread = get(f"{THREADS}/threads?member={BRAIN_B}")
check(len(thread) == 1, "B has one thread, the same before and after the change")

for name in ("a", "b"):
    code, _ = send("DELETE", f"{BRAINS}/brains/{name}")
    check(code == 204, f"brain {name} let go")
    code, _ = send("DELETE", f"{BODIES}/bodies/{name}")
    check(code == 204, f"body {name} let go")
check(get(BRAINS + "/brains") == [] and get(BODIES + "/bodies") == [], "the hosts carry nothing")
check(send("GET", f"{BODIES}/bodies/a")[0] == 404, "a body let go is not there")
for name in ("a", "b"):  # UNIT-145: made once (the same spec again is no making), let go once
    life = [x["ce_type"] for x in r.entries(f"body_{name}_events") if x["ce_type"] in ("body.made", "body.let-go")]
    check(life == ["body.made", "body.let-go"], f"{name}'s stream tells it was made and let go: {life}")

print("PASS")
PY
