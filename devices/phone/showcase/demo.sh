#!/bin/sh
# The phone alone (UNIT-151), on a real homeserver. The demo is a plain MCP
# client of the phones — raw JSON-RPC over streamable HTTP, each session's
# notifications read off its GET stream — and, on the side, the homeserver's
# setup and a person on the network the way Element is. It checks:
#   - two phones (and a third for the group) on one host, PUT /phones/{id};
#   - carol's send to bob's account: bob's screen shows it, and bob's client
#     gets notifications/resources/updated on screen:// (carol's gets none);
#     read marks the chat read; screen:// is the chat that changed, alone and
#     both ways, glance every chat, and what bob sent is signed Bob, not You;
#   - silent: carol's message pushes nothing to bob; glance shows it; on
#     again, bob is told once;
#   - off: only power answers (every other tool "off: the phone is off"),
#     the screen is dark, carol's messages push nothing and wait; on again,
#     the screen lit is pushed and glance shows them unread;
#   - the chats are the phone's account's: a second, fresh client of bob's
#     phone sees the same screen;
#   - a group: carol makes "work" with bob and dan (empty, it pushes
#     nothing: UNIT-267), writes, edits (bob's
#     screen shows the new text, "edited") and deletes ("deleted"), each
#     pushed; bob may not delete carol's group; carol deletes it and it is
#     gone from bob's screen;
#   - a person registered with a token, as Element does, opens a DM with bob
#     (pushes nothing) and writes; it
#     arrives like any other message; bob answers by the person's name and
#     the person reads it;
#   - an alarm (UNIT-272): bob sets one for the next minute by his phone's own
#     clock; it rings once on screen://, alone, silent or not; dropped, one does
#     not; carol sets one and switches her phone off, to miss it;
#   - presence follows power (UNIT-157), as the person's client sees it: bob
#     online; silent, unavailable "silent"; off, offline; on, online again;
#     bob is left off for phase two.
# Phase two (demo.sh restarted), after the host is restarted: it carried
# nothing, bob is still offline; PUT again, bob is online to the person; carol,
# PUT again, is told of the alarm she missed, once.
# run.sh does both, the restart between them.
set -eu
exec python3 -u - "$@" <<'PY'
import calendar, hashlib, hmac, json, sys, threading, time
import urllib.error, urllib.parse, urllib.request as u

HS = "http://tuwunel:8008"
HOST = "http://phone:8080"
SERVER = "units.test"
SHARED_SECRET = "showcase-shared-secret"
REG_TOKEN = "showcase-registration"
PROTOCOL = "2025-06-18"


def check(ok, what):
    if not ok:
        raise SystemExit("FAIL: " + what)
    print("ok:", what, flush=True)


def wait(what, fn, seconds=60):
    deadline = time.monotonic() + seconds
    while True:
        try:
            got = fn()
            if got:
                return got
        except Exception:
            pass
        if time.monotonic() > deadline:
            raise SystemExit("FAIL: timed out waiting for " + what)
        time.sleep(0.5)


def http(method, url, body=None, token=None, headers=None):
    data = None if body is None else json.dumps(body).encode()
    req = u.Request(url, data=data, method=method)
    req.add_header("Content-Type", "application/json")
    for k, v in (headers or {}).items():
        req.add_header(k, v)
    if token:
        req.add_header("Authorization", "Bearer " + token)
    try:
        with u.urlopen(req, timeout=30) as r:
            code, raw = r.status, r.read()
    except urllib.error.HTTPError as e:
        code, raw = e.code, e.read()
    try:
        return code, (json.loads(raw) if raw else None)
    except ValueError:
        return code, raw.decode(errors="replace")


def q(s):
    return urllib.parse.quote(s, safe="")


def uid(local):
    return f"@{local}:{SERVER}"


# ---------------- a plain MCP client ----------------

class MCP:
    """One session with one phone: requests POSTed, answers read as JSON or
    SSE, server notifications read off the session's GET stream."""

    def __init__(self, phone):
        self.url = f"{HOST}/phones/{phone}/mcp"
        self.sid = None
        self.next = 0
        self.notes = []
        out = self.request("initialize", {"protocolVersion": PROTOCOL, "capabilities": {},
                                          "clientInfo": {"name": "showcase", "version": "0"}})
        check(out["result"]["capabilities"]["resources"].get("subscribe"), f"{phone}'s phone offers a subscribable screen")
        self.post({"jsonrpc": "2.0", "method": "notifications/initialized"})
        threading.Thread(target=self.listen, daemon=True).start()
        self.request("resources/subscribe", {"uri": "screen://"})

    def headers(self):
        h = {"Accept": "application/json, text/event-stream", "MCP-Protocol-Version": PROTOCOL}
        if self.sid:
            h["Mcp-Session-Id"] = self.sid
        return h

    def post(self, msg):
        req = u.Request(self.url, data=json.dumps(msg).encode(), method="POST",
                        headers={"Content-Type": "application/json", **self.headers()})
        with u.urlopen(req, timeout=60) as r:
            self.sid = r.headers.get("Mcp-Session-Id") or self.sid
            raw = r.read().decode()
            if r.headers.get("Content-Type", "").startswith("text/event-stream"):
                for line in raw.splitlines():
                    if line.startswith("data:"):
                        m = json.loads(line[5:])
                        if "id" in m and m.get("id") == msg.get("id"):
                            return m
                        if m.get("method"):
                            self.notes.append(m)
                return None
            return json.loads(raw) if raw.strip() else None

    def request(self, method, params):
        self.next += 1
        out = self.post({"jsonrpc": "2.0", "id": self.next, "method": method, "params": params})
        if out is None or "error" in out:
            raise SystemExit(f"FAIL: {method}: {out}")
        return out

    def listen(self):
        req = u.Request(self.url, method="GET", headers=self.headers())
        with u.urlopen(req, timeout=3600) as r:
            for line in r:
                line = line.decode().strip()
                if line.startswith("data:"):
                    self.notes.append(json.loads(line[5:]))

    def updates(self):
        return [n for n in self.notes if n.get("method") == "notifications/resources/updated"
                and n["params"]["uri"] == "screen://"]

    def call(self, name, args=None):
        """A tool call: (structured answer, text, refused)."""
        res = self.request("tools/call", {"name": name, "arguments": args or {}})["result"]
        text = res["content"][0]["text"] if res.get("content") else ""
        return res.get("structuredContent"), text, bool(res.get("isError"))

    def must(self, name, args=None):
        out, text, refused = self.call(name, args)
        if refused:
            raise SystemExit(f"FAIL: {name}({args}): {text}")
        return out

    def glance(self):
        return self.must("glance")["text"]

    def screen(self):
        return self.request("resources/read", {"uri": "screen://"})["result"]["contents"][0]["text"]

    def tools(self):
        return sorted(t["name"] for t in self.request("tools/list", {})["result"]["tools"])


def pushed(c, before, what, seconds=15):
    wait(what, lambda: len(c.updates()) > before, seconds)
    check(True, what)


def quiet(c, before, what, seconds=4):
    time.sleep(seconds)
    check(len(c.updates()) == before, what)


def shows(c, text, what, seconds=15):
    s = wait(what, lambda: (lambda g: g if text in g else None)(c.glance()), seconds)
    check(True, what)
    return s


def presence(token, who):
    code, out = http("GET", HS + f"/_matrix/client/v3/presence/{q(who)}/status", token=token)
    return (out.get("presence"), out.get("status_msg") or "") if code == 200 else (None, f"{code} {out}")


def sees(token, who, want, what, seconds=15):
    wait(what, lambda: presence(token, who) == want, seconds)
    check(True, what)


wait("the homeserver", lambda: http("GET", HS + "/_matrix/client/versions")[0] == 200)
wait("the phone host", lambda: http("GET", HOST + "/health")[0] == 200)

# ---------------- phase two: the host restarted ----------------

if sys.argv[1:] == ["restarted"]:
    code, out = http("POST", HS + "/_matrix/client/v3/login", {"type": "m.login.password",
                     "identifier": {"type": "m.id.user", "user": "yurii"}, "password": "showcase-person"})
    check(code == 200, f"the person logs in again: {code}")
    person = out["access_token"]
    check(http("GET", HOST + "/phones")[1] == [], "the restarted host carries no phone")
    check(presence(person, uid("phone_bob"))[0] == "offline", "bob, left off, is still offline to the person")
    code, v = http("PUT", f"{HOST}/phones/bob", {"name": "Bob"})
    check(code == 201 and v["power"] == "on", "PUT /phones/bob again: the same phone, on")
    sees(person, uid("phone_bob"), ("online", ""), "PUT again after the restart, bob is online to the person")
    code, v = http("PUT", f"{HOST}/phones/carol", {"name": "Carol"})
    check(code == 201 and [a["text"] for a in v["alarms"]] == ["feed the cat"], "carol's alarm outlived the host")
    at = v["alarms"][0]["at"]
    due = calendar.timegm(time.strptime(at, "%Y-%m-%dT%H:%M:%SZ"))
    time.sleep(max(0, due + 62 - time.time()))  # over a minute past, it is missed, not late
    carol = MCP("carol")
    pushed(carol, 0, "somebody holds carol's phone again: told of what was missed")
    s = carol.screen()
    print(s)
    check("Missed alarm, " in s and "feed the cat" in s, "carol's screen shows the alarm missed, with its words")
    quiet(carol, len(carol.updates()), "told once")
    check(http("GET", f"{HOST}/phones/carol")[1]["alarms"] == [], "and it is set no more")
    print("PASS: the host restarted")
    sys.exit(0)

# ---------------- the homeserver's setup ----------------

# A server admin by the shared secret (Synapse's admin register, which
# tuwunel has too), who makes the phone host's sender an admin: delete_group
# calls the admin API as it.
code, nonce = http("GET", HS + "/_synapse/admin/v1/register")
mac = hmac.new(SHARED_SECRET.encode(), digestmod=hashlib.sha1)
mac.update(b"\x00".join([nonce["nonce"].encode(), b"admin", b"showcase-admin", b"admin"]))
code, admin = http("POST", HS + "/_synapse/admin/v1/register", {"nonce": nonce["nonce"], "username": "admin",
                   "password": "showcase-admin", "admin": True, "mac": mac.hexdigest()})
check(code == 200, f"a server admin made by the shared secret: {code}")
code, out = http("PUT", HS + f"/_synapse/admin/v2/users/{q(uid('phonehost'))}", {"admin": True}, token=admin["access_token"])
check(code in (200, 201), f"the phone host's sender is a server admin: {code} {out}")

# ---------------- the phones ----------------

for pid, name in (("carol", "Carol"), ("bob", "Bob"), ("dan", "Dan")):
    code, v = http("PUT", f"{HOST}/phones/{pid}", {"name": name})
    check(code == 201 and v["user_id"] == uid("phone_" + pid) and v["power"] == "on" and v["mcp"] == f"/phones/{pid}/mcp",
          f"PUT /phones/{pid} makes {name}'s phone, its account {v.get('user_id')}")
code, listed = http("GET", HOST + "/phones")
check([p["id"] for p in listed] == ["bob", "carol", "dan"], "GET /phones lists the three")

carol, bob, dan = MCP("carol"), MCP("bob"), MCP("dan")
check(bob.tools() == sorted(["glance", "read", "send", "create_group", "edit", "delete", "leave", "delete_group", "power", "set_alarm", "drop_alarm"]),
      "a phone's tools: glance, read, send, create_group, edit, delete, leave, delete_group, power, set_alarm, drop_alarm")
check("No chats yet" in bob.glance(), "a new phone's screen has no chats")

# ---------------- on: send, pushed, glance, read ----------------

b0, c0 = len(bob.updates()), len(carol.updates())
out = carol.must("send", {"to": uid("phone_bob"), "text": "hi bob"})
check(out["chat"].startswith("!"), f"carol writes to bob's account: a DM opened, {out['chat']}")
pushed(bob, b0, "bob's client gets notifications/resources/updated on screen://")
s = bob.screen()
print(s)
check("Carol — 1 unread" in s and "Carol: hi bob" in s, "bob's screen shows carol's message, unread")
check("Carol: hi bob" in bob.glance(), "glance shows it too")
quiet(carol, c0, "carol's own message pushes nothing to carol", seconds=2)
r = bob.must("read", {"chat": "Carol"})
check(r["kind"] == "dm" and r["with"] == uid("phone_carol") and r["messages"][-1]["text"] == "hi bob",
      "bob reads the chat by carol's name: the DM, her message with its id")
check("Nothing unread" in bob.glance(), "read, the chat is read")
c0 = len(carol.updates())
bob.must("send", {"to": "Carol", "text": "hi carol"})
pushed(carol, c0, "bob answers by the chat's name: carol's client is told")
shows(carol, "Bob: hi carol", "carol's screen shows bob's answer")

# ---------------- silent ----------------

check(bob.must("power", {"mode": "silent"}) == {"power": "silent", "was": "on"}, "bob's phone silent")
b0 = len(bob.updates())
carol.must("send", {"to": "Bob", "text": "psst"})
quiet(bob, b0, "silent: nothing pushed to bob's client")
s = shows(bob, "Carol: psst", "silent: glance shows carol's message")
check(", silent" in s and "1 unread" in s, "the screen says silent, 1 unread")
code, v = http("GET", HOST + "/phones/bob")
check(v["counts"]["held"] >= 1, f"the host counts what it held back: {v['counts']}")
bob.must("power", {"mode": "on"})
pushed(bob, b0, "on again with something new: bob's client is told once")
bob.must("read", {"chat": "Carol"})

# ---------------- off ----------------

check(bob.must("power", {"mode": "off"})["power"] == "off", "bob's phone off")
for tool, args in (("glance", {}), ("read", {"chat": "Carol"}), ("send", {"to": "Carol", "text": "x"}),
                   ("create_group", {"name": "x", "members": [uid("phone_dan")]}), ("edit", {"message": "$x", "text": "x"}),
                   ("delete", {"message": "$x"}), ("leave", {"chat": "Carol"}), ("delete_group", {"chat": "Carol"})):
    _, text, refused = bob.call(tool, args)
    check(refused and text == "off: the phone is off", f"off: {tool} answers {text!r}")
check("dark" in bob.screen(), "off: the screen is dark")
b0 = len(bob.updates())
carol.must("send", {"to": "Bob", "text": "are you there?"})
carol.must("send", {"to": "Bob", "text": "call me"})
quiet(bob, b0, "off: nothing pushed")
check("dark" in bob.screen(), "off: still dark")
bob.must("power", {"mode": "on"})
pushed(bob, b0, "on again: the screen lit is pushed")
s = bob.glance()
print(s)
check("2 unread" in s and "Carol: are you there?" in s and "Carol: call me" in s, "what came while off waited, unread")

# ---------------- the chats are the account's ----------------

other = MCP("bob")
check(other.glance() == bob.glance(), "a second, fresh client of bob's phone sees the same screen")
other.must("read", {"chat": "Carol"})
check("Nothing unread" in bob.glance(), "read through one client, read for the other")

# ---------------- a group, an edit, a delete ----------------

b0 = len(bob.updates())
g = carol.must("create_group", {"name": "work", "members": [uid("phone_bob"), uid("phone_dan")]})
quiet(bob, b0, "carol makes the group work with bob and dan: nothing written yet, nothing pushed to bob")
check("work (group)" in bob.glance(), "the empty group stands on bob's glance")
b0 = len(bob.updates())
m = carol.must("send", {"to": "work", "text": "standup at 10"})
pushed(bob, b0, "carol writes in work: pushed to bob")
shows(bob, "work (group) — 1 unread", "bob's screen shows work, 1 unread")
s = bob.screen()
print(s)
check("Carol: standup at 10" in s and "hi carol" not in s and "call me" not in s, "screen:// is work alone, not the DM with carol")
whole = bob.glance()
check("Carol: call me" in whole and "You:" not in whole, "glance has every chat")
time.sleep(1)
b0 = len(bob.updates())
carol.must("edit", {"message": m["message"], "text": "standup at 11"})
pushed(bob, b0, "carol edits it: pushed to bob")
s = shows(bob, "Carol: standup at 11 (edited)", "bob's screen shows the new text, edited")
check("standup at 10" not in s, "the old text is gone from the screen")
_, text, refused = bob.call("edit", {"message": m["message"], "text": "hacked"})
check(refused and text.startswith("forbidden"), f"bob may not edit carol's message: {text}")
time.sleep(1)
b0 = len(bob.updates())
carol.must("delete", {"message": m["message"]})
pushed(bob, b0, "carol deletes it: pushed to bob")
s = shows(bob, "Carol: (deleted)", "bob's screen shows it deleted")
print(s)
r = bob.must("read", {"chat": "work"})
check(r["kind"] == "group" and len(r["members"]) == 3, "bob reads work: a group of three")
_, text, refused = bob.call("delete_group", {"chat": "work"})
check(refused and text.startswith("forbidden"), f"bob may not delete carol's group: {text}")
time.sleep(1)
b0 = len(bob.updates())
carol.must("delete_group", {"chat": g["chat"]})
pushed(bob, b0, "carol deletes the group: bob's screen is told")
wait("work gone from bob's screen", lambda: "work" not in bob.glance(), 15)
check(True, "the group is gone from bob's screen")
code, _ = http("GET", HS + f"/_synapse/admin/v1/rooms/{q(g['chat'])}", token=admin["access_token"])
check(code == 404 or wait("the room purged", lambda: http("GET", HS + f"/_synapse/admin/v1/rooms/{q(g['chat'])}",
      token=admin["access_token"])[0] == 404, 15), "the group's room is gone from the server")

# ---------------- a person, as Element ----------------

body = {"username": "yurii", "password": "showcase-person", "initial_device_display_name": "showcase"}
code, out = http("POST", HS + "/_matrix/client/v3/register", body)
for _ in range(5):
    if code == 200:
        break
    check(code == 401 and "session" in out, f"registration asks for its stages: {code}")
    flow = next((f["stages"] for f in out["flows"] if "m.login.registration_token" in f["stages"]), out["flows"][0]["stages"])
    stage = next(s for s in flow if s not in out.get("completed", []))
    auth = {"type": stage, "session": out["session"]}
    if stage == "m.login.registration_token":
        auth["token"] = REG_TOKEN
    code, out = http("POST", HS + "/_matrix/client/v3/register", {**body, "auth": auth})
check(code == 200, f"a person registers with the registration token, as Element does: {code}")
person = out["access_token"]
http("PUT", HS + f"/_matrix/client/v3/profile/{q(uid('yurii'))}/displayname", {"displayname": "Yurii"}, token=person)
time.sleep(1)
b0 = len(bob.updates())
code, dm = http("POST", HS + "/_matrix/client/v3/createRoom",
                {"preset": "trusted_private_chat", "is_direct": True, "invite": [uid("phone_bob")]}, token=person)
check(code == 200, "the person opens a DM with bob's phone")
wait("bob's phone to join the person's DM", lambda: uid("phone_bob") in http(
    "GET", HS + f"/_matrix/client/v3/rooms/{q(dm['room_id'])}/joined_members", token=person)[1]["joined"], 15)
quiet(bob, b0, "the invite alone pushes nothing to bob")
code, _ = http("PUT", HS + f"/_matrix/client/v3/rooms/{q(dm['room_id'])}/send/m.room.message/t{time.time_ns()}",
               {"msgtype": "m.text", "body": "hello bob, it's yurii"}, token=person)
check(code == 200, "the person writes to bob")
pushed(bob, b0, "the person's message pushes to bob's client like any other")
s = shows(bob, "Yurii: hello bob, it's yurii", "bob's screen shows the person's message")
print(s)
bob.must("send", {"to": "Yurii", "text": "hi yurii"})
s = bob.screen()
print(s)
check("Yurii: hello bob, it's yurii" in s and "Bob: hi yurii" in s and "You:" not in s,
      "the chat both ways, what bob's phone sent signed Bob")
code, msgs = http("GET", HS + f"/_matrix/client/v3/rooms/{q(dm['room_id'])}/messages?dir=b&limit=10", token=person)
check(any(e["sender"] == uid("phone_bob") and e["content"].get("body") == "hi yurii" for e in msgs["chunk"]),
      "bob answers by the person's name; the person reads it")

# ---------------- an alarm ----------------

code, v = http("PUT", f"{HOST}/phones/bob", {"name": "Bob", "timezone": "Asia/Tokyo"})
check(code == 200 and v["timezone"] == "Asia/Tokyo", "bob's phone goes by Tokyo's clock")
if time.time() % 60 > 45:
    time.sleep(61 - time.time() % 60)
due = int(time.time() // 60 + 1) * 60
tokyo = lambda t: time.strftime("%H:%M", time.gmtime(t + 9 * 3600))
time.sleep(1)
b0, c0 = len(bob.updates()), len(carol.updates())
_, text, refused = bob.call("set_alarm", {"time": tokyo(due), "text": "leave for work"})
print(text)
check(not refused and tokyo(due) in text, "bob sets an alarm for the next minute, answered with when it will ring")
bob.must("set_alarm", {"time": tokyo(due + 3600), "text": "tea", "every_day": True})
bob.must("set_alarm", {"time": tokyo(due + 60), "text": "never mind"})
bob.must("drop_alarm", {"time": tokyo(due + 60)})
_, text, refused = bob.call("set_alarm", {"time": tokyo(due), "text": "again"})
check(refused and text.startswith("limit"), f"a second at the same time is refused: {text}")
check("leave for work" in bob.glance(), "glance shows the alarms set")
carol.must("set_alarm", {"time": time.strftime("%H:%M", time.gmtime(due)), "text": "feed the cat"})
carol.must("power", {"mode": "off"})
bob.must("power", {"mode": "silent"})
check(len(bob.updates()) == b0, "setting alarms pushes nothing")
pushed(bob, b0, "at its time bob's silent phone rings", 75)
check(-1 < time.time() - due < 5, "in time")
s = bob.screen()
print(s)
check("Alarm, " in s and "leave for work" in s and "not a message" in s and "tea" in s, "the screen shows the alarm, its words, and those still set")
check("Yurii" not in s and "Carol" not in s, "alone, no chat beside it")
bob.must("power", {"mode": "on"})
quiet(bob, b0 + 1, "told once")
check(len(carol.updates()) == c0, "carol's phone, off, does not ring")
time.sleep(max(0, due + 63 - time.time()))
check(len(bob.updates()) == b0 + 1, "the dropped alarm does not ring")

# ---------------- presence follows power ----------------

sees(person, uid("phone_bob"), ("online", ""), "bob's phone on: online to the person")
bob.must("power", {"mode": "silent"})
sees(person, uid("phone_bob"), ("unavailable", "silent"), "silent: unavailable, \"silent\"")
bob.must("power", {"mode": "off"})
sees(person, uid("phone_bob"), ("offline", ""), "off: offline")
bob.must("power", {"mode": "on"})
sees(person, uid("phone_bob"), ("online", ""), "on again: online")
bob.must("power", {"mode": "off"})
sees(person, uid("phone_bob"), ("offline", ""), "bob left off for the host's restart")

print("PASS")
PY
