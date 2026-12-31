"""A stand-in for the engines behind speaking and hearing, OpenAI-shaped:
/v1/audio/speech answers a tone as long as the text would take to say,
/v1/audio/transcriptions the same words whatever it is given. GET /calls says
how often each was asked. With SILENT_URL it is a router too, as LiteLLM would be:
the model silent is passed on there (engines/tts/silent), counted apart.
DELAY is how many seconds a voice takes over each text before it answers."""

import io
import json
import math
import os
import struct
import time
import urllib.request
import wave
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

RATE = 24000
PER_CHAR = 0.06  # seconds
SLOW = 35  # seconds a text that begins with "Slowly" takes to be made, for who needs a slow voice
DELAY = float(os.environ.get("DELAY", "0"))
SILENT_URL = os.environ.get("SILENT_URL")
calls = {"speech": 0, "transcriptions": 0, "silent": 0}


def tone(seconds):
    out = io.BytesIO()
    with wave.open(out, "wb") as w:
        w.setnchannels(1)
        w.setsampwidth(2)
        w.setframerate(RATE)
        w.writeframes(b"".join(struct.pack("<h", int(8000 * math.sin(2 * math.pi * 300 * i / RATE)))
                               for i in range(int(seconds * RATE))))
    return out.getvalue()


class Engines(BaseHTTPRequestHandler):
    def answer(self, kind, body):
        self.send_response(200)
        self.send_header("Content-Type", kind)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def do_GET(self):
        self.answer("application/json", json.dumps(calls).encode())

    def do_POST(self):
        body = self.rfile.read(int(self.headers.get("Content-Length") or 0))
        if self.path == "/v1/audio/speech":
            asked = json.loads(body)
            if SILENT_URL and asked["model"] == "silent":
                calls["silent"] += 1
                req = urllib.request.Request(SILENT_URL + "/audio/speech", body, {"Content-Type": "application/json"})
                with urllib.request.urlopen(req, timeout=10) as res:
                    self.answer("audio/wav", res.read())
                return
            calls["speech"] += 1
            text = asked["input"]
            time.sleep(DELAY)
            if text.startswith("Slowly"):
                time.sleep(SLOW)
            self.answer("audio/wav", tone(PER_CHAR * len(text)))
        elif self.path == "/v1/audio/transcriptions":
            calls["transcriptions"] += 1
            self.answer("application/json", b'{"text": "as the recogniser heard it", "language": "en"}')
        else:
            self.send_error(404)

    def log_message(self, *args):
        pass


ThreadingHTTPServer(("", 8000), Engines).serve_forever()
