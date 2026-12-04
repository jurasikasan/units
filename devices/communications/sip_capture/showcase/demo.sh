#!/bin/sh
# The phone dials the far end; the call runs its course (183 with early media,
# answer at 8 s, the far end's BYE at 12 s). Then capture_events must say the
# call is stored, under the SIP Call-ID phone's own events carry, and the
# stored bytes must be the sha256 it names: a classic pcap with the call's SIP
# and RTP both ways. The pcap and its URL go to /out for replay.sh.
set -eu
exec python3 -u - <<'PY'
import hashlib, json, socket, struct, time, urllib.request as u
from datetime import datetime

def post(host, msg, sid=None):
    h = {"Content-Type": "application/json", "Accept": "application/json, text/event-stream"}
    if sid:
        h["Mcp-Session-Id"] = sid
    resp = u.urlopen(u.Request(f"http://{host}:8080/mcp", data=json.dumps(msg).encode(), headers=h))
    body = resp.read().decode()
    data = [l[5:] for l in body.splitlines() if l.startswith("data:")] or [body]
    return resp.headers.get("Mcp-Session-Id"), (json.loads(data[0]) if data[0].strip() else None)

def call(host, name, args):
    sid, _ = post(host, {"jsonrpc": "2.0", "id": 0, "method": "initialize", "params": {
        "protocolVersion": "2025-06-18", "capabilities": {}, "clientInfo": {"name": "showcase", "version": "0"}}})
    post(host, {"jsonrpc": "2.0", "method": "notifications/initialized"}, sid)
    _, res = post(host, {"jsonrpc": "2.0", "id": 1, "method": "tools/call",
                         "params": {"name": name, "arguments": args}}, sid)
    res = res["result"]
    if res.get("isError"):
        raise RuntimeError(res["content"][0]["text"])
    return res["structuredContent"]

def events(stream):
    r = socket.create_connection(("redis", 6379)).makefile("rwb")
    args = [b"XRANGE", stream.encode(), b"-", b"+"]
    r.write(b"*%d\r\n" % len(args) + b"".join(b"$%d\r\n%s\r\n" % (len(a), a) for a in args)); r.flush()
    def read():
        line = r.readline().rstrip(b"\r\n"); k, rest = line[:1], line[1:]
        if k == b"*": return [read() for _ in range(int(rest))]
        if k == b"$": return r.read(int(rest) + 2)[:-2].decode()
        return rest.decode()
    return [dict(zip(f[::2], f[1::2])) for _, f in read()]

def wait(stream, ok, what, timeout=40):
    end = time.time() + timeout
    while time.time() < end:
        for e in events(stream):
            if ok(e):
                return e
        time.sleep(0.2)
    raise SystemExit(f"FAIL: no {what} on {stream}")

problems = []
def check(cond, what):
    print(f"  {'ok  ' if cond else 'MISS'} {what}")
    if not cond:
        problems.append(what)

print("== the phone dials; the far end plays its leg")
cid = call("phone", "dial", {"to": "+15550199"})["call_id"]
ended = wait("phone_events", lambda e: e["ce_type"] == "phone.call.ended" and json.loads(e["data"])["call_id"] == cid, "phone.call.ended")
sip_call_id = json.loads(ended["data"])["sip_call_id"]
print(f"  phone call {cid}, SIP Call-ID {sip_call_id}: ended", json.loads(ended["data"])["reason"])

print("== the capture says it stored the call")
stored = wait("capture_events", lambda e: e["ce_type"] == "capture.call.stored" and e["ce_subject"] == sip_call_id, "capture.call.stored")
d = json.loads(stored["data"])
print("  ", json.dumps(d))
check(stored["ce_source"] == "/devices/communications/sip_capture", "source is the unit")
check(d["sip_call_id"] == sip_call_id, "its sip_call_id is phone's")
check(d["to"].startswith("sip:+15550199@"), "to is the dialled number")
check(d["cut"] == "ended", "cut at the call's end, not by idleness")
dur = (datetime.fromisoformat(d["ended_at"].replace("Z", "+00:00")) - datetime.fromisoformat(d["started_at"].replace("Z", "+00:00"))).total_seconds()
check(abs(dur - 12) < 0.5, f"started to ended is the call's 12 s ({dur:.2f} s)")

pcap = u.urlopen(d["url"]).read()
check(hashlib.sha256(pcap).hexdigest() == d["sha256"] and len(pcap) == d["bytes"], "the URL's bytes are the sha256 and size named")
check(struct.unpack("<I", pcap[:4])[0] == 0xa1b2c3d4 and struct.unpack("<I", pcap[20:24])[0] == 1, "a classic pcap, Ethernet")

# what is in it: UDP datagrams by port
sip = {"out": 0, "in": 0}; rtp = {"out": 0, "in": 0}; off = 24
while off + 16 <= len(pcap):
    n = struct.unpack("<I", pcap[off + 8:off + 12])[0]; fr = pcap[off + 16:off + 16 + n]; off += 16 + n
    ihl = (fr[14] & 0x0f) * 4; sp, dp = struct.unpack("!HH", fr[14 + ihl:14 + ihl + 4])
    if 5070 in (sp, dp):
        sip["out" if sp == 5070 else "in"] += 1
    elif 42000 <= sp <= 42199 or 42000 <= dp <= 42199:
        rtp["out" if 42000 <= sp <= 42199 else "in"] += 1
print(f"  {d['packets']} packets: SIP {sip}, RTP {rtp}")
check(sip["out"] >= 3 and sip["in"] >= 4, "SIP both ways (INVITE, ACK, 200 to BYE; 100, 183, 200, BYE)")
check(rtp["in"] > 500 and rtp["out"] > 100, "RTP both ways (12 s of the far end's, 4 s of phone's)")

open("/out/capture.pcap", "wb").write(pcap)
open("/out/url", "w").write(d["url"])
if problems:
    raise SystemExit("FAIL: " + "; ".join(problems))
print("OK: the call is one stored pcap, tied to phone's call by its SIP Call-ID")
PY
