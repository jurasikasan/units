#!/bin/sh
# Phones in the world (UNIT-152): space, the bodies and devices/phone
# together. The demo is whoever runs the world and the phone host, and the
# bodies' heads. It checks:
#   - two phones made on the host (PUT /phones/{id}), each registered in
#     space as a thing whose server.json remote is the phone's MCP: red lies
#     in the tavern, blue in the square;
#   - a in the tavern picks up red, b in the square picks up blue: each
#     phone's tools on its holder's MCP;
#   - a writes to blue's account through its own MCP (red__send): b's eye
#     sees blue's screen with it, from urn:thing:blue:; a's act-complete
#     names the thing;
#   - b switches blue off through its MCP; a writes again: nothing reaches
#     b's eye, blue answers only power; on again, the screen lit reaches the
#     eye and glance shows the message waited, unread;
#   - b gives blue to c in the square: its tools leave b's MCP and appear on
#     c's; c's glance shows the chats b had (they are the phone's account's);
#     c answers by the chat's name, and a sees it on red's screen;
#   - space.thing-* on space_events, space.thing-given among them.
set -eu
exec python3 -u - <<'PY'
import json, sys, time
import urllib.request as u
sys.path.insert(0, "/")
from lib import Redis, check, get, send, tool, wait

H, S, P = "http://bodies:8080", "http://space:8080", "http://phone:8080"
SERVER_NAME = "units.test"
DESC = {"a": "a tall woman in a grey coat", "b": "a small man in a yellow raincoat", "c": "a grey dog with one ear up"}
PHONES = {"red": ("Red", "a red phone", "tavern"), "blue": ("Blue", "a blue phone in a rubber case", "square")}
r = Redis()


def account(pid):
    return f"@phone_{pid}:{SERVER_NAME}"


def server(pid):
    """The phone's server.json, as the host would register it with the MCP Registry."""
    return {"$schema": "https://static.modelcontextprotocol.io/schemas/2025-12-11/server.schema.json",
            "name": f"io.github.example/phone-{pid}", "title": PHONES[pid][0] + " phone",
            "description": "A phone: a Matrix account with a messenger, and a screen.", "version": "0.1.0",
            "remotes": [{"type": "streamable-http", "url": f"{P}/phones/{pid}/mcp"}]}


def mcp(name, method, params):
    body = json.dumps({"jsonrpc": "2.0", "id": 1, "method": method, "params": params}).encode()
    req = u.Request(f"{H}/bodies/{name}/mcp", data=body,
                    headers={"Content-Type": "application/json", "Accept": "application/json, text/event-stream"})
    return json.load(u.urlopen(req, timeout=60))["result"]


def tools(name):
    """The names name's head is offered now."""
    return sorted(t["name"] for t in mcp(name, "tools/list", {})["tools"])


def has(name, pid):
    return f"{pid}__glance" in tools(name)


def refused(name, t, args):
    """A tool call through name's body that the thing refuses: its text."""
    res = mcp(name, "tools/call", {"name": t, "arguments": args})
    return res["content"][0]["text"] if res.get("isError") else None


def last_id(stream):
    got = r.command("XREVRANGE", stream, "+", "-", "COUNT", "1")
    return got[0][0] if got else "0-0"


def entries_after(stream, mark):
    out = []
    for _, fields in r.command("XRANGE", stream, "(" + mark, "+") or []:
        e = dict(zip(fields[::2], fields[1::2]))
        e["data"] = json.loads(e.get("data") or "null") or {}
        out.append(e)
    return out


def seen_after(name, mark, source, text=None):
    """name's sight recognitions after mark from source (with text in it)."""
    return [e["data"] for e in entries_after(f"body_{name}_events", mark)
            if e["ce_type"] == "sightrecog.recognition-complete" and e["data"].get("source") == source
            and (text is None or text in (e["data"].get("text") or ""))]


def act(name, t, args):
    out = tool(f"{H}/bodies/{name}/mcp", t, args)
    check(out == args, f"{name}'s {t}({args}) answers at once")


def glance(name, pid):
    return tool(f"{H}/bodies/{name}/mcp", f"{pid}__glance", {})["text"]


space0 = last_id("space_events")

# --- three bodies with an eye: a in the tavern, b and c in the square -------
for n in "abc":
    code, out = send("PUT", f"{H}/bodies/{n}", {"description": DESC[n], "senses": ["sight"]})
    check(code in (200, 201), f"body {n} made with an eye: {code}")
for n in "abc":
    wait(f"{n}'s eye with sight behind it", lambda: get(f"{H}/bodies/{n}")["eyes"][0]["sense"])
for n, loc in (("a", "tavern"), ("b", "square"), ("c", "square")):
    code, _ = send("PUT", f"{S}/occupants/{n}", {"location": loc, "body": f"{H}/bodies/{n}"})
    check(code == 201, f"{n} in the {loc}")
marks = {n: last_id(f"body_{n}_events") for n in "abc"}

# --- two phones on the host, each registered in space as a thing ------------
wait("the homeserver behind the phone host", lambda: send("PUT", f"{P}/phones/red", {"name": "Red"})[0] == 201, seconds=60)
code, v = send("PUT", f"{P}/phones/blue", {"name": "Blue"})
check(code == 201 and v["user_id"] == account("blue") and v["mcp"] == "/phones/blue/mcp",
      f"two phones on the host, red and blue, each its own Matrix account ({v['user_id']})")
for pid, (_, desc, loc) in PHONES.items():
    code, out = send("PUT", f"{S}/things/{pid}", {"description": desc, "location": loc, "server": server(pid)})
    check(code == 201 and out["location"] == loc, f"{pid} registered in space by its server.json, lying in the {loc}")
wait("a to see red lie in the tavern", lambda: seen_after("a", marks["a"], "urn:thing:red:", PHONES["red"][1]), seconds=30)
wait("b to see blue lie in the square", lambda: seen_after("b", marks["b"], "urn:thing:blue:", PHONES["blue"][1]), seconds=30)
check(not seen_after("a", marks["a"], "urn:thing:blue:") and not seen_after("b", marks["b"], "urn:thing:red:"),
      "each sees the phone lying where it is, not the other")

# --- a picks up red, b picks up blue -----------------------------------------
act("a", "pick_up", {"thing": "red"})
act("b", "pick_up", {"thing": "blue"})
wait("red's tools on a's MCP", lambda: has("a", "red"), seconds=30)
wait("blue's tools on b's MCP", lambda: has("b", "blue"), seconds=30)
check([t for t in tools("b") if t.startswith("blue__")] == sorted(
      "blue__" + t for t in ("glance", "read", "send", "create_group", "edit", "delete", "leave", "delete_group", "power")),
      "the phone's tools on its holder's MCP, under its id")
check(not has("a", "blue") and not has("b", "red") and not has("c", "blue"), "each phone only in its holder's hands")
held = get(f"{H}/bodies/b")["held"]
check(held[0]["id"] == "blue" and held[0]["mcp"] == f"{P}/phones/blue/mcp" and held[0]["answers"],
      "b's body holds blue at the url from its server.json, and it answers")
check("No chats yet" in glance("b", "blue"), "blue's screen has no chats yet")

# --- a writes to blue: b's eye sees blue's screen ----------------------------
time.sleep(1)  # b's body subscribed to blue's screen once it answered
marks = {n: last_id(f"body_{n}_events") for n in "abc"}
out = tool(f"{H}/bodies/a/mcp", "red__send", {"to": account("blue"), "text": "meet me at the tavern"})
check(out["chat"].startswith("!"), f"a writes to blue's account through its own MCP (red__send): {out['chat']}")
got = wait("blue's screen on b's eye", lambda: seen_after("b", marks["b"], "urn:thing:blue:", "Red: meet me at the tavern"), seconds=30)
print("b sees:", got[-1]["text"])
check("1 unread" in got[-1]["text"], "b's eye sees blue's screen, from urn:thing:blue:: Red's message, unread")
check(not seen_after("c", marks["c"], "urn:thing:blue:", "meet me"), "c beside b does not see the screen of a phone in b's hands")
sent = [e["data"] for e in entries_after("body_a_events", marks["a"])
        if e["ce_type"] == "body.act-complete" and e["data"].get("tool") == "send"]
check(len(sent) == 1 and sent[0].get("thing") == "red" and not sent[0]["is_error"],
      "a's body.act-complete: tool send, thing red")

# --- b switches blue off; a writes again; on, and the message waited --------
out = tool(f"{H}/bodies/b/mcp", "blue__power", {"mode": "off"})
check(out["power"] == "off", "b switches blue off through its MCP")
mark = last_id("body_b_events")
tool(f"{H}/bodies/a/mcp", "red__send", {"to": account("blue"), "text": "are you coming?"})
time.sleep(5)
check(not seen_after("b", mark, "urn:thing:blue:", "are you coming?"), "a writes again: nothing reaches b's eye")
text = refused("b", "blue__glance", {})
check(text is not None and "off: the phone is off" in text, f"off, blue answers only power: glance {text!r}")
out = tool(f"{H}/bodies/b/mcp", "blue__power", {"mode": "on"})
check(out["power"] == "on", "b switches it on")
got = wait("the lit screen on b's eye", lambda: seen_after("b", mark, "urn:thing:blue:", "Red: are you coming?"), seconds=30)
check(True, "on: the screen lit reaches b's eye, the message that waited on it")
s = glance("b", "blue")
print(s)
check("Red: are you coming?" in s and "unread" in s, "b's glance: the message waited, unread")

# --- b gives blue to c: the chats and the tools go with it ------------------
act("b", "give", {"thing": "blue", "to": "c"})
wait("blue in c's hands", lambda: has("c", "blue"), seconds=30)
wait("blue out of b's", lambda: not has("b", "blue"), seconds=30)
check(not any(t.startswith("blue__") for t in tools("b")) and get(f"{S}/things/blue")["held_by"] == "c",
      "given: blue's tools gone from b's MCP, on c's; held by c")
s = glance("c", "blue")
print(s)
check("Red" in s and "Red: are you coming?" in s, "c's glance shows the chats b had: the account is the phone's")
r_ = tool(f"{H}/bodies/c/mcp", "blue__read", {"chat": "Red"})
check([m["text"] for m in r_["messages"]][-2:] == ["meet me at the tavern", "are you coming?"],
      "c reads the chat with Red: both messages")
mark = last_id("body_a_events")
tool(f"{H}/bodies/c/mcp", "blue__send", {"to": "Red", "text": "woof"})
wait("red's screen on a's eye", lambda: seen_after("a", mark, "urn:thing:red:", "Blue: woof"), seconds=30)
check(True, "c answers by the chat's name; a's eye sees it on red's screen")

# --- events -----------------------------------------------------------------
gives = [e["data"] for e in entries_after("body_b_events", marks["b"])
         if e["ce_type"] == "body.act-complete" and e["data"].get("tool") == "give"]
check(len(gives) == 1 and gives[0]["args"] == {"thing": "blue", "to": "c"} and "thing" not in gives[0],
      "b's body.act-complete for give: the body's own act, the thing in its args")
got = []
for e in entries_after("space_events", space0):
    if e["ce_type"].startswith("space.thing-"):
        got.append(e["ce_type"] + " " + e["ce_subject"])
print("space_events:", got)
check(got == ["space.thing-made red", "space.thing-made blue", "space.thing-picked-up red",
              "space.thing-picked-up blue", "space.thing-given blue"],
      "space.thing-* for each: made, picked up, given")
print("PASS: phones")
PY
