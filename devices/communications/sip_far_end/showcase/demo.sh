#!/bin/sh
# One resident far end, told through MCP which leg to play before each call;
# sip_phone dials it three times. The early-media call: ringing with early media at
# 1.2 s, answered at 8 s, ended by the far end at 12 s, each within 200 ms;
# hearing hears the ringback before the answer and the 1 kHz tone's level
# (-15 dBFS RMS) after it. A call whose 183 names PCMA and whose 200 names PCMU:
# the phone rings in the one and is answered in the other. The refused call: 503 at once, no ringing. Each
# load returns the record it read. Exits non-zero on any miss.
#
#   docker compose up --build --abort-on-container-exit --exit-code-from demo
set -eu
exec python3 -u - <<'PY'
import json, socket, time, urllib.request as u
from datetime import datetime

TOL = 0.2
sessions, problems = {}, []

def post(host, msg, sid=None):
    h = {"Content-Type": "application/json", "Accept": "application/json, text/event-stream"}
    if sid:
        h["Mcp-Session-Id"] = sid
    resp = u.urlopen(u.Request(f"http://{host}:8080/mcp", data=json.dumps(msg).encode(), headers=h))
    body = resp.read().decode()
    data = [l[5:] for l in body.splitlines() if l.startswith("data:")] or [body]
    return resp.headers.get("Mcp-Session-Id"), (json.loads(data[0]) if data[0].strip() else None)

def call(host, name, args):
    if host not in sessions:
        sid, _ = post(host, {"jsonrpc": "2.0", "id": 0, "method": "initialize", "params": {
            "protocolVersion": "2025-06-18", "capabilities": {},
            "clientInfo": {"name": "showcase", "version": "0"}}})
        post(host, {"jsonrpc": "2.0", "method": "notifications/initialized"}, sid)
        sessions[host] = sid
    _, res = post(host, {"jsonrpc": "2.0", "id": 1, "method": "tools/call",
                         "params": {"name": name, "arguments": args}}, sessions[host])
    res = res["result"]
    if res.get("isError"):
        raise RuntimeError(res["content"][0]["text"])
    return res["structuredContent"]

def events(host, stream):
    r = socket.create_connection((host, 6379)).makefile("rwb")
    args = [b"XRANGE", stream.encode(), b"-", b"+"]
    r.write(b"*%d\r\n" % len(args) + b"".join(b"$%d\r\n%s\r\n" % (len(a), a) for a in args)); r.flush()
    def read():
        line = r.readline().rstrip(b"\r\n"); k, rest = line[:1], line[1:]
        if k == b"*": return [read() for _ in range(int(rest))]
        if k == b"$": return r.read(int(rest) + 2)[:-2].decode()
        return rest.decode()
    return [dict(zip(f[::2], f[1::2])) for _, f in read()]

def at(e):
    return datetime.fromisoformat(e["ce_time"].replace("Z", "+00:00")).timestamp()

def wait(host, stream, ce_type, since, timeout=30):
    end = time.time() + timeout
    while time.time() < end:
        for e in events(host, stream):
            if e["ce_type"] == ce_type and at(e) >= since:
                return e
        time.sleep(0.05)
    raise SystemExit(f"FAIL: no {ce_type} on {host}")

def near(what, got, want):
    ok = abs(got - want) <= TOL
    print(f"  {what:34} {got:7.3f} s, recorded {want:6.3f} s  {'ok' if ok else 'MISS'}")
    if not ok:
        problems.append(what)

def ready(host):
    for _ in range(60):
        try:
            u.urlopen(f"http://{host}:8080/health", timeout=2)
            return
        except Exception:
            time.sleep(1)
    raise SystemExit(f"FAIL: {host} never came up")

for host in ("phone", "far-end", "hearing"):
    ready(host)

def load(leg, final):
    rec = call("far-end", "load", {"pcap": f"/tmp/{leg}.pcap"})
    print(f"  far_end.load {leg}:", json.dumps(rec)[:160])
    if (rec.get("final") or {}).get("status") != final:
        problems.append(f"load {leg} did not read a final {final}")

print("== early media, answer, the far end hangs up")
load("early_answer", 200)
ear = call("hearing", "open", {"recognize": ["tones", "level"], "tones_plan": "eu", "level_interval_ms": 1000})
t0 = time.time()
cid = call("phone", "dial", {"to": "+15550199"})["call_id"]
ringing = wait("redis", "phone_events", "phone.call.ringing", t0)
call("phone", "listen", {"call_id": cid, "to": ear["audio_in"]})
answered = wait("redis", "phone_events", "phone.call.answered", t0)
ended = wait("redis", "phone_events", "phone.call.ended", t0)
time.sleep(1)
call("hearing", "close", {"session_id": ear["session_id"]})
rd = json.loads(ringing["data"])
print("  ringing:", rd); print("  ended:", ended["data"])
if not rd.get("early_media"):
    problems.append("ringing without early media")
near("ringing (183 with SDP)", at(ringing) - t0, 1.2)
near("answered (200)", at(answered) - t0, 8.0)
near("ended (the far end's BYE)", at(ended) - t0, 12.0)

heard = [e for e in events("redis", "hearing_events")]
tones = [json.loads(e["data"]) for e in heard if e["ce_type"] == "tonerecog.start-of-input"]
levels = [(at(e), json.loads(e["data"])) for e in heard
          if e["ce_type"] == "levelrecog.recognition-complete" and json.loads(e["data"]).get("finding") == "level"]
print("  tones heard:", [t["tone"] for t in tones])
if "ringback" not in [t["tone"] for t in tones]:
    problems.append("hearing heard no ringback in the early media")
after = [d["level_dbfs"] for t, d in levels if at(answered) + 1.2 < t <= at(ended)]
print("  levels after the answer (dBFS):", [round(v, 1) for v in after])
if len(after) < 2 or any(abs(v + 15) > 1.5 for v in after):
    problems.append("the answered tone's level is not -15 dBFS")

print("== PCMA in the 183, PCMU in the 200")
load("codec_at_answer", 200)
t0 = time.time()
call("phone", "dial", {"to": "+15550199"})
codecs = {}
for what in ("ringing", "answered", "ended"):
    codecs[what] = json.loads(wait("redis", "phone_events", f"phone.call.{what}", t0)["data"]).get("codec")
print("  codec:", codecs)
if codecs != {"ringing": "PCMA", "answered": "PCMU", "ended": "PCMU"}:
    problems.append(f"the phone's codecs {codecs}, not PCMA until the answer and PCMU from it")

print("== refused: 503 at once, the next leg through the same far end")
load("refused_503", 503)
t0 = time.time()
call("phone", "dial", {"to": "+15550199"})
ended = wait("redis", "phone_events", "phone.call.ended", t0)
d = json.loads(ended["data"]); print("  ended:", d)
if d.get("sip_status") != 503:
    problems.append("not ended with 503")
near("ended (503)", at(ended) - t0, 0.03)
kinds = [e["ce_type"] for e in events("redis", "phone_events") if at(e) >= t0]
if "phone.call.ringing" in kinds or "phone.call.progress" in kinds:
    problems.append("progress where the record had none")

if problems:
    raise SystemExit("FAIL: " + "; ".join(problems))
print("OK: one far end replayed three loaded legs as their records did")
PY
