"""A scripted mind that streams (UNIT-240): OpenAI's POST /v1/chat/completions
answered as server-sent chunks, slowly, as a model writes. A few words of
thought first, then speak_aloud with its text in small argument fragments.

Which phrase comes is read from the request: the number of speak_aloud calls
among its recalled assistant messages. The first is three sentences at an
even pace; the second has a short first sentence, a long second one and a
third written slowly, so the demo can cut in during the second while the
model is still writing. Past them, skip_turn; so too when the new moment is
only the body's own act.

GET /requests: a summary of each request — what it was sent, when each
sentence's last fragment went out, when its last chunk went out, and whether
the caller went away before the end (gone)."""

import json
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

PHRASES = [
    (["The train to the city leaves at nine. ", "Please be on time at the platform. ", "It will not wait for anyone."],
     [(5, 0.15)] * 3),
    (["Of course. ",
      "The museum opens at ten in the morning and closes at six in the evening, every single day of the week except monday, when it stays closed. ",
      "Tickets are sold at the door, and children under seven go in for free."],
     [(4, 0.1), (6, 0.08), (3, 0.5)]),
]
REQUESTS = []


def now_ms():
    return int(time.time() * 1000)


def said(messages):
    return sum(1 for m in messages if m.get("role") == "assistant"
               for c in (m.get("tool_calls") or []) if c["function"]["name"] == "speak_aloud")


def text_of(m):
    return m["content"] if isinstance(m["content"], str) else " | ".join(p.get("text", "") for p in m["content"])


def only_the_body(msg):
    parts = msg["content"] if isinstance(msg["content"], list) else [{"text": msg["content"]}]
    return all(" body] " in p.get("text", "") for p in parts)


def chunk(delta, finish=None):
    return {"id": "c", "object": "chat.completion.chunk", "created": 0, "model": "c",
            "choices": [{"index": 0, "delta": delta, "finish_reason": finish}]}


def call(index, args, cid=None, name=None):
    tc = {"index": index, "function": {"arguments": args}}
    if cid:
        tc.update(id=cid, type="function")
        tc["function"]["name"] = name
    return chunk({"tool_calls": [tc]})


class Door(BaseHTTPRequestHandler):
    def do_GET(self):
        if self.path == "/health":
            self._json(200, {"status": "ok"})
        elif self.path == "/requests":
            self._json(200, REQUESTS)
        else:
            self._json(404, {"error": "not found"})

    def do_POST(self):
        if self.path != "/v1/chat/completions":
            self._json(404, {"error": "not found"})
            return
        body = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        msgs = body["messages"]
        n = said(msgs)
        rec = {"model": body["model"], "stream": body.get("stream", False), "said": n,
               "tools": sorted(t["function"]["name"] for t in body.get("tools") or []),
               "last": text_of(msgs[-1]), "asked_ms": now_ms(), "sentences_ms": [], "last_chunk_ms": None,
               "gone": False, "phrase": None}
        REQUESTS.append(rec)
        k = len(REQUESTS)
        self.send_response(200)
        self.send_header("Content-Type", "text/event-stream")
        self.send_header("Cache-Control", "no-cache")
        self.end_headers()
        cid = f"call_c_{k}"
        try:
            if only_the_body(msgs[-1]) or "speak_aloud" not in rec["tools"] or n >= len(PHRASES):
                print(f"model: heard {rec['last']!r}; skips", flush=True)
                self._send(chunk({"role": "assistant", "content": "Nothing to say; I wait."}))
                self._send(call(0, "{}", cid, "skip_turn"))
            else:
                sentences, pace = PHRASES[n]
                rec["phrase"] = "".join(sentences).strip()
                print(f"model: heard {rec['last']!r}; streams {rec['phrase']!r}", flush=True)
                self._send(chunk({"role": "assistant", "content": "Someone spoke; "}))
                time.sleep(0.1)
                self._send(chunk({"content": "I answer."}))
                self._send(call(0, '{"text":"', cid, "speak_aloud"))
                for sentence, (size, wait) in zip(sentences, pace):
                    for i in range(0, len(sentence), size):
                        time.sleep(wait)
                        self._send(call(0, json.dumps(sentence[i:i + size])[1:-1]))
                    rec["sentences_ms"].append(now_ms())
                self._send(call(0, '"}'))
            self._send(chunk({}, "tool_calls"))
            rec["last_chunk_ms"] = now_ms()
            self.wfile.write(b"data: [DONE]\n\n")
            self.wfile.flush()
        except (BrokenPipeError, ConnectionResetError):
            rec["gone"] = True
            print(f"model: the caller went away at {now_ms()}", flush=True)
        self.close_connection = True

    def _send(self, obj):
        self.wfile.write(b"data: " + json.dumps(obj).encode() + b"\n\n")
        self.wfile.flush()

    def _json(self, code, obj):
        raw = json.dumps(obj).encode()
        self.send_response(code)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(raw)))
        self.end_headers()
        self.wfile.write(raw)

    def log_message(self, *args):
        pass


ThreadingHTTPServer.daemon_threads = True
ThreadingHTTPServer(("0.0.0.0", 8000), Door).serve_forever()
