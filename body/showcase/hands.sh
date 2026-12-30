#!/bin/sh
# Hands (UNIT-148): the demo is A's head, and space. It checks:
#   - A is made with an eye (sight behind it); its tools are its own: pick_up,
#     drop, give, go among them, nothing of a phone;
#   - A's pick_up("phone") answers at once and is an act on A's stream; space
#     (the demo) reads it and puts the phone into A's hands:
#     PUT /bodies/a/held/phone with the phone's MCP URL and its token;
#   - the phone's tools appear on A's /mcp as phone__dial, phone__hang_up;
#     GET /bodies/a tells it held and answering, and never its token;
#   - A calls phone__dial("112") through its own MCP: the phone's answer, and
#     a body.act-complete with thing phone, tool dial, on A's stream;
#   - the screen the call changed comes back as A's own sight: a
#     sightrecog.recognition-complete from /bodies/a/sight whose source is
#     urn:thing:phone: and whose text is the screen's;
#   - A's drop("phone") is an act; space lets the phone go
#     (DELETE /bodies/a/held/phone): its tools are gone from A's /mcp.
set -eu
exec python3 -u - <<'PY'
import json, sys
import urllib.request as u
sys.path.insert(0, "/")
from lib import Redis, acts, check, get, send, tool, wait

H = "http://bodies:8080"
MCP = H + "/bodies/a/mcp"
PHONE = {"mcp": "http://phone:8080/mcp", "headers": {"Authorization": "Bearer showcase-token"}}
r = Redis()


def tools():
    """tools/list on A's MCP: the names a head is offered now."""
    body = json.dumps({"jsonrpc": "2.0", "id": 1, "method": "tools/list", "params": {}}).encode()
    req = u.Request(MCP, data=body, headers={"Content-Type": "application/json", "Accept": "application/json, text/event-stream"})
    return sorted(t["name"] for t in json.load(u.urlopen(req, timeout=10))["result"]["tools"])


code, out = send("PUT", H + "/bodies/a", {"description": "a tall woman in a grey coat", "senses": ["sight"]})
check(code == 201, f"PUT /bodies/a makes A with an eye: {code}")
wait("A's eye with sight behind it", lambda: get(H + "/bodies/a")["eyes"][0]["sense"])
names = tools()
print("A's tools:", names)
check({"pick_up", "drop", "give", "go"} <= set(names) and not [n for n in names if n.startswith("phone__")],
      "A's tools are its own: pick_up, drop, give, go among them, nothing of a phone")

out = tool(MCP, "pick_up", {"thing": "phone"})
check(out == {"thing": "phone"}, f"pick_up answers at once with what was asked: {out}")
picked = wait("A's pick_up on its stream", lambda: acts(r.entries("body_a_events"), "pick_up"))
check(picked[0]["data"]["args"] == {"thing": "phone"}, "space reads A's pick_up(phone) on A's stream")

code, out = send("PUT", H + "/bodies/a/held/phone", PHONE)
print("PUT /bodies/a/held/phone:", code, out)
check(code == 201 and out["id"] == "phone" and "showcase-token" not in json.dumps(out),
      "space puts the phone into A's hands; its token is not told back")
wait("the phone's tools on A's MCP", lambda: "phone__dial" in tools(), seconds=30)
names = tools()
print("A's tools:", names)
check({"phone__dial", "phone__hang_up"} <= set(names), "the phone's tools are on A's MCP as phone__<tool>")
held = get(H + "/bodies/a")["held"]
print("held:", held)
check(len(held) == 1 and held[0]["answers"] and held[0]["mcp"] == PHONE["mcp"] and "showcase-token" not in json.dumps(held),
      "GET /bodies/a tells the phone held and answering, never its token")

out = tool(MCP, "phone__dial", {"number": "112"})
check(out == {"calling": "112"}, f"A dials through its own MCP; the phone answers: {out}")
called = [e for e in acts(r.entries("body_a_events"), "dial") if e["data"].get("thing") == "phone"]
check(len(called) == 1 and called[0]["data"]["args"] == {"number": "112"} and called[0]["data"]["result"] == {"calling": "112"}
      and not called[0]["data"]["is_error"],
      "the call is A's act on its stream: thing phone, tool dial, its args and result")


def seen():
    for e in r.entries("body_a_events"):
        if e["ce_type"] == "sightrecog.recognition-complete" and e["data"].get("source") == "urn:thing:phone:":
            return e
    return None


e = wait("the phone's screen on A's eye", seen, seconds=30)
print("A saw:", e["data"])
check(e["ce_source"] == "/bodies/a/sight" and "calling 112" in e["data"]["text"]
      and e["data"]["input_type"] == "description",
      "the screen the call changed is A's own sight, its source the phone (urn:thing:phone:)")

out = tool(MCP, "drop", {"thing": "phone"})
check(out == {"thing": "phone"} and acts(r.entries("body_a_events"), "drop"), "A's drop(phone) is an act on its stream")
code, _ = send("DELETE", H + "/bodies/a/held/phone")
check(code == 204, "space takes the phone out of A's hands")
names = tools()
check(not [n for n in names if n.startswith("phone__")] and get(H + "/bodies/a")["held"] == [],
      f"let go, the phone's tools are gone from A's MCP: {names}")
print("PASS")
PY
