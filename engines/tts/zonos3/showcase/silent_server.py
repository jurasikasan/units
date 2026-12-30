#!/usr/bin/env python3
"""zonos3-server's place taken by one that is silent on demand (UNIT-269): the
input says what comes. "always silent": full length, all but zeros. "always
short": 0.13 s. "silent once ...": silent the first time a text is asked, speech
after. "noise once ...": a rumble the first time. "fails once ...": a 500 the first time. "only alone ...": silent
in the short-text mode; "only with it ...": silent without. Anything else: a tone. Started by server.py itself (ZONOS3_SERVER_BIN),
with zonos3-server's own arguments."""
import array
import http.server
import io
import json
import math
import os
import random
import sys
import wave

sys.path.insert(0, "/app")
import voices as vx  # noqa: E402

args = dict(zip(sys.argv, sys.argv[1:]))
SPEAKERS = [{"id": p.upstream_id} for p in vx.scan(args["--tts-default-voices-dir"]).values()]
LANGS = [b.partition("=")[0] for a, b in zip(sys.argv, sys.argv[1:]) if a == "--laci-heads"]
asked = {}


def clip(seconds, peak):
    b = io.BytesIO()
    with wave.open(b, "wb") as w:
        w.setnchannels(1)
        w.setsampwidth(2)
        w.setframerate(44100)
        w.writeframes(array.array("h", [int(peak * math.sin(i / 20)) for i in range(int(seconds * 44100))]).tobytes())
    return b.getvalue()


def rumble(seconds):
    r, a, b, out = random.Random(254), 0.0, 0.0, array.array("h")
    for _ in range(int(seconds * 44100)):
        a += 0.03 * (r.gauss(0, 1) - a)
        b += 0.03 * (a - b)
        out.append(int(max(-32000, min(32000, 90000 * b))))
    o = io.BytesIO()
    with wave.open(o, "wb") as w:
        w.setnchannels(1)
        w.setsampwidth(2)
        w.setframerate(44100)
        w.writeframes(out.tobytes())
    return o.getvalue()


class H(http.server.BaseHTTPRequestHandler):
    def _send(self, ctype, body):
        self.send_response(200)
        self.send_header("Content-Type", ctype)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def do_GET(self):
        self._send("application/json", json.dumps({
            "speakers": SPEAKERS, "pause_tokens": {"markers": ["\ue004"]},
            "laci_languages": LANGS}).encode())

    def do_POST(self):
        body = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        text = body["input"]
        asked[text] = asked.get(text, 0) + 1
        if text.startswith("fails once") and asked[text] == 1:
            self.send_response(500)
            self.send_header("Content-Length", "0")
            self.end_headers()
            return
        if text.startswith("only with it") and body["short_text"] != "auto":
            wav = clip(0.07, 0)
        elif text.startswith("only alone") and body["short_text"] != "off":
            wav = clip(0.07, 0)
        elif text.startswith("always noise") or (text.startswith("noise once") and asked[text] == 1):
            wav = rumble(1.4)
        elif text.startswith("always short"):
            wav = clip(0.13, 9000)
        elif text.startswith("always silent") or (text.startswith("silent once") and asked[text] == 1):
            wav = clip(2.6, 17)
        else:
            wav = clip(1.0, 9000)
        self._send("audio/wav", wav)

    def log_message(self, *_):
        pass


print("silent_server: in zonos3-server's place", os.getpid(), flush=True)
http.server.ThreadingHTTPServer(("127.0.0.1", int(args["--port"])), H).serve_forever()
