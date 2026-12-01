"""The recorder's showcase: a call of two legs recorded, the far one relayed on.

The demo plays the far end, the near end and the listener behind the recorder.
It checks each track holds its own tone where it was sent, the mix both, the
relay every packet byte for byte, and the events on recorder_events.
"""

import json
import math
import random
import socket
import struct
import sys
import threading
import time
import urllib.request as u

MCP = "http://recorder:8080/mcp"
RATE = 16000
failures = []


def check(ok, what):
    print(("  ok   " if ok else "  FAIL ") + what)
    if not ok:
        failures.append(what)


def call(name, args):
    body = json.dumps({"jsonrpc": "2.0", "id": 1, "method": "tools/call",
                       "params": {"name": name, "arguments": args,
                                  "_meta": {"traceparent": "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"}}}).encode()
    r = u.Request(MCP, data=body, headers={"Content-Type": "application/json",
                                           "Accept": "application/json, text/event-stream"})
    res = json.load(u.urlopen(r, timeout=120))["result"]
    if res.get("isError"):
        raise RuntimeError(res["content"][0]["text"])
    return res["structuredContent"]


def ulaw(v):
    sign = 0x80 if v < 0 else 0
    v = min(abs(v), 32635) + 0x84
    exp = 7
    mask = 0x4000
    while v & mask == 0 and exp > 0:
        exp -= 1
        mask >>= 1
    return ~(sign | exp << 4 | (v >> (exp + 3)) & 0x0F) & 0xFF


def send_tone(addr, pt, hz, seconds, delay, sent):
    """20 ms RTP packets in real time: PCMU at 8 kHz (pt 0) or L16 at 48 kHz (pt 96)."""
    time.sleep(delay)
    host, port = addr.rsplit(":", 1)
    rate, per = (48000, 960) if pt == 96 else (8000, 160)
    sock = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
    ssrc, seq, ts, t0 = random.getrandbits(32), random.getrandbits(16), random.getrandbits(32), time.monotonic()
    for i in range(int(seconds * 50)):
        samples = [int(8000 * math.sin(2 * math.pi * hz * (i * per + k) / rate)) for k in range(per)]
        payload = struct.pack(f"!{per}h", *samples) if pt == 96 else bytes(ulaw(s) for s in samples)
        pkt = struct.pack("!BBHII", 0x80, pt, seq & 0xFFFF, ts & 0xFFFFFFFF, ssrc) + payload
        sock.sendto(pkt, (host, int(port)))
        sent.append(pkt)
        seq, ts = seq + 1, ts + per
        time.sleep(max(0, t0 + (i + 1) * 0.02 - time.monotonic()))


def power(pcm, start_s, end_s, hz):
    """Goertzel: the power of hz in pcm between two times, per sample."""
    seg = pcm[int(start_s * RATE):int(end_s * RATE)]
    w = 2 * math.cos(2 * math.pi * hz / RATE)
    s1 = s2 = 0.0
    for v in seg:
        s1, s2 = v + w * s1 - s2, s1
    n = len(seg) or 1
    return (s1 * s1 + s2 * s2 - w * s1 * s2) / (n * n)


def wav_samples(url):
    b = u.urlopen(url, timeout=30).read()
    assert b[:4] == b"RIFF" and struct.unpack("<I", b[24:28])[0] == RATE, "not 16 kHz WAV"
    return list(struct.unpack(f"<{(len(b) - 44) // 2}h", b[44:]))


def xrange_events():
    r = socket.create_connection(("redis", 6379)).makefile("rwb")
    r.write(b"*4\r\n$6\r\nXRANGE\r\n$15\r\nrecorder_events\r\n$1\r\n-\r\n$1\r\n+\r\n")
    r.flush()

    def read():
        line = r.readline().rstrip(b"\r\n")
        k, rest = line[:1], line[1:]
        if k == b"*":
            return [read() for _ in range(int(rest))]
        if k == b"$":
            return r.read(int(rest) + 2)[:-2].decode()
        return rest.decode()
    return [dict(zip(f[::2], f[1::2])) for _, f in read()]


# The listener behind the recorder (where hearing would be): what the far leg relays.
onward = socket.socket(socket.AF_INET, socket.SOCK_DGRAM)
onward.bind(("0.0.0.0", 5555))
onward.settimeout(0.5)
relayed = []


def listen():
    while True:
        try:
            relayed.append(onward.recv(2048))
        except socket.timeout:
            if done.is_set():
                return


done = threading.Event()
threading.Thread(target=listen, daemon=True).start()

for _ in range(60):
    try:
        s = call("open", {"legs": ["far", "near"], "name": "showcase-call", "relay": {"far": "demo:5555"}})
        break
    except Exception:
        time.sleep(1)
else:
    sys.exit("recorder never answered open")
legs = {leg["leg"]: leg["address"] for leg in s["legs"]}
print("open:", json.dumps(s))

far_sent, near_sent = [], []
t_far = threading.Thread(target=send_tone, args=(legs["far"], 0, 440, 1.0, 0.0, far_sent))
t_near = threading.Thread(target=send_tone, args=(legs["near"], 96, 1000, 1.0, 0.5, near_sent))
t_far.start(); t_near.start(); t_far.join(); t_near.join()
time.sleep(0.2)

rec = call("close", {"session_id": s["session_id"]})
done.set()
time.sleep(0.6)
print("close:", json.dumps(rec, indent=1))

print("\nthe record")
check(rec["completion_cause"] == "stopped", "completion_cause stopped")
check(1400 <= rec["duration_ms"] <= 1800, f"duration about 1.5 s: {rec['duration_ms']} ms")
tracks = {t["leg"]: t for t in rec["tracks"]}
check(tracks["far"]["packets"] == 50 and tracks["near"]["packets"] == 50, "50 packets on each leg")
for t in rec["tracks"] + [{"leg": "mix", "file": rec.get("mix")}]:
    f = t.get("file") or {}
    check(f.get("url", "").endswith(f"/v1/recordings/showcase-call.{t['leg']}.wav") and len(f.get("sha256", "")) == 64,
          f"{t['leg']}: stored as {f.get('url')}")

print("\nwhat was recorded, read back from artifact_store")
far = wav_samples(tracks["far"]["file"]["url"])
near = wav_samples(tracks["near"]["file"]["url"])
mix = wav_samples(rec["mix"]["url"])
check(len(far) == len(near) == len(mix), f"one timeline: {len(far)} samples in each file")
LOUD, QUIET = 1e6, 1e5
check(power(far, 0.1, 0.9, 440) > LOUD, "far track: 440 Hz from 0 to 1 s")
check(power(far, 1.1, 1.4, 440) < QUIET, "far track: silence after it")
check(power(far, 0.6, 0.9, 1000) < QUIET, "far track: nothing of the near end")
check(power(near, 0.1, 0.4, 1000) < QUIET, "near track: silence for the first half second")
check(power(near, 0.6, 1.4, 1000) > LOUD, "near track: 1000 Hz from 0.5 to 1.5 s")
check(power(mix, 0.1, 0.4, 440) > LOUD and power(mix, 1.1, 1.4, 1000) > LOUD, "mix: both, each where it was")
check(power(mix, 0.6, 0.9, 440) > LOUD and power(mix, 0.6, 0.9, 1000) > LOUD, "mix: both at once where they overlap")
by_sha = u.urlopen(f"http://artifact_store:8094/v1/_sha256/{rec['mix']['sha256']}", timeout=30).read()
check(len(by_sha) == rec["mix"]["size"], "mix read by its sha256 too, as a thread's audio block would point at it")

print("\nthe relay (far leg → where hearing would listen)")
check(len(relayed) == len(far_sent) and relayed == far_sent, f"{len(relayed)} of {len(far_sent)} packets, byte for byte")

print("\nrecorder_events")
evs = xrange_events()
for e in evs:
    print(f"  {e['ce_type']:28} {e['ce_subject']}  {e['data'][:100]}")
types = [e["ce_type"] for e in evs]
check(types == ["recorder.start-of-input", "recorder.start-of-input", "recorder.record-complete"],
      "start-of-input per leg, then record-complete")
check(all(e.get("ce_traceparent", "").startswith("00-4bf92f35") for e in evs), "each event carries the open call's traceparent")
check(json.loads(evs[-1]["data"])["mix"]["sha256"] == rec["mix"]["sha256"], "record-complete names the same files close answered")

if failures:
    print(f"\nFAIL: {len(failures)}")
    sys.exit(1)
print("\nOK")
