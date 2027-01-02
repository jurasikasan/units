#!/bin/sh
# Hands (UNIT-148): the demo is A's head, and space. It checks:
#   - A is made with an eye (sight behind it); its tools are its own: pick_up,
#     drop, give, go among them, nothing of a phone;
#   - A's pick_up("phone"): its body asks space (the demo), POST
#     /things/phone/take, and then what A holds, GET /occupants/a/held, which
#     answers the phone's MCP URL and its token; one space refuses is the act's
#     own answer, in space's words;
#   - the phone's tools appear on A's /mcp as phone__dial, phone__hang_up;
#     GET /bodies/a tells it held and answering, and never its token;
#   - A calls phone__dial("112") through its own MCP: the phone's answer, and
#     a body.act-complete with thing phone, tool dial, on A's stream;
#   - the screen the call changed comes back as A's own sight: a
#     sightrecog.recognition-complete from /bodies/a/sight whose source is
#     urn:thing:phone: and whose text is the screen's;
#   - B gives A a cup: space has it, says that something changed (POST
#     /bodies/a/held), and A asks; one put there with no word said is found by
#     itself; nobody but space says what A holds (409 space_knows);
#   - A's drop("phone") is asked of space too; its tools are gone from A's
#     /mcp, and what A holds is space's list.
set -eu
exec python3 -u - <<'PY'
import json, sys, threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import urllib.request as u
sys.path.insert(0, "/")
from lib import Redis, acts, check, get, send, tool, wait

H = "http://bodies:8080"
MCP = H + "/bodies/a/mcp"
PHONE = {"mcp": "http://phone:8080/mcp", "headers": {"Authorization": "Bearer showcase-token"}}
r = Redis()
ASKED = []


LIES = {"phone": {"description": "a black phone", **PHONE}}  # where A is
HELD = {}  # by A, as GET /occupants/a/held tells it


class Space(BaseHTTPRequestHandler):
    """Space, as far as a body asks it: what lies here, and what A holds."""

    def do_GET(self):
        if self.path == "/occupants/a/held":
            return self.answer(200, {"things": [{"id": k, "since": "2027-01-01T00:00:00Z", **v} for k, v in sorted(HELD.items())]})
        self.answer(404, {"error": "not_found: " + self.path})

    def do_POST(self):
        by = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        ASKED.append((self.path, by))
        _, _, thing, how = self.path.split("/")
        here, there = (LIES, HELD) if how == "take" else (HELD, LIES)
        if thing not in here:
            return self.answer(409, {"error": f"Nothing called {thing} can be picked up here."})
        there[thing] = here.pop(thing)
        self.answer(204)

    def answer(self, code, what=None):
        out = b"" if what is None else json.dumps(what).encode()
        self.send_response(code)
        self.send_header("Content-Length", str(len(out)))
        self.end_headers()
        self.wfile.write(out)

    def log_message(self, *args):
        pass


threading.Thread(target=ThreadingHTTPServer(("", 8080), Space).serve_forever, daemon=True).start()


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

call = {"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": "pick_up", "arguments": {"thing": "ship"}}}
code, out = send("POST", MCP, call, {"Accept": "application/json, text/event-stream"})
check(out["result"].get("isError") and out["result"]["content"][0]["text"] == "Nothing called ship can be picked up here.",
      "space refuses a ship: pick_up's own answer, in space's words")
out = tool(MCP, "pick_up", {"thing": "phone"})
check(out == {"thing": "phone"} and ASKED[-1] == ("/things/phone/take", {"by": "a"}), f"pick_up asks space and is done: {out}")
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

def ids():
    return [t["id"] for t in get(H + "/bodies/a")["held"]]


HELD["cup"] = {"description": "a cup", "by": "b"}
code, _ = send("POST", H + "/bodies/a/held")
check(code == 204 and ids() == ["cup", "phone"], f"b gives A a cup: at space's word A asks, and holds {ids()}")
del HELD["cup"]
HELD["key"] = {"description": "a key"}
wait("A to find the cup gone and a key there, with no word said", lambda: ids() == ["key", "phone"], seconds=15)
check("phone__dial" in tools(), "the phone stays as it was, its tools on A's MCP")
code, out = send("PUT", H + "/bodies/a/held/stone", {"description": "a stone"})
check(code == 409 and out.startswith("space_knows") and ids() == ["key", "phone"], f"nobody but space says what A holds: {out.strip()}")
del HELD["key"]

out = tool(MCP, "drop", {"thing": "phone"})
check(out == {"thing": "phone"} and ASKED[-1] == ("/things/phone/drop", {"by": "a"}) and acts(r.entries("body_a_events"), "drop"),
      "A's drop(phone) asks space, and is an act on its stream")
names = tools()
check(not [n for n in names if n.startswith("phone__")] and ids() == [],
      f"let go, the phone's tools are gone from A's MCP: {names}")
print("PASS")
PY
