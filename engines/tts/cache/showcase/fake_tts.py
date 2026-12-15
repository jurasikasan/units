"""An OpenAI-shaped TTS that takes a second per phrase and counts its calls:
what the cache stands in front of, without an engine's image or its minutes.
GET /calls says how many speeches it was asked for, GET /heard the texts it
was given, one per line."""
import hashlib
import http.server
import json
import time

calls = 0
heard = []


class H(http.server.BaseHTTPRequestHandler):
    def _send(self, code, ctype, body):
        self.send_response(code)
        self.send_header("Content-Type", ctype)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def do_GET(self):
        if self.path == "/health":
            self._send(200, "application/json", b'{"status":"ok"}')
        elif self.path == "/calls":
            self._send(200, "application/json", json.dumps({"calls": calls}).encode())
        elif self.path == "/heard":
            self._send(200, "text/plain; charset=utf-8", "".join(t + "\n" for t in heard).encode())
        elif self.path == "/v1/audio/voices":
            self._send(200, "application/json", b'{"voices":[{"id":"ru_vera","gender":"female","langs":["ru"]}]}')
        else:
            self._send(404, "application/json", b'{"error":{"message":"not found"}}')

    def do_POST(self):
        global calls
        calls += 1
        try:
            body = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        except ValueError:
            self._send(400, "application/json", b'{"error":{"message":"the body is not JSON"}}')
            return
        heard.append(str(body.get("input", "")))
        if body.get("voice") == "nobody":
            self._send(400, "application/json", b'{"error":{"message":"voice nobody: no such voice"}}')
            return
        if body.get("stream_format") == "sse":
            self._send(200, "text/event-stream", b'data: {"type":"speech.audio.done"}\n\n')
            return
        time.sleep(1.0)  # synthesis
        # A different "WAV" each call: a hit is the first call's bytes, not a remake.
        seed = f"{calls} {json.dumps(body, sort_keys=True)}".encode()
        self._send(200, "audio/wav", b"RIFF" + hashlib.sha256(seed).digest() * 64)

    def log_message(self, *_):
        pass


http.server.ThreadingHTTPServer(("", 8000), H).serve_forever()
