"""A model door that thinks nothing: OpenAI's POST /v1/chat/completions,
answering with what it was given, and keeping a summary of every request
for the demo to read (GET /requests). The showcase is about the brain's
walls, not about a model's mind.

A picture is summarised by the sha256 of the bytes its data: URL carries,
so the demo can tell the frame it put in artifact_store reached the model
as bytes, not as a reference into our stores.

Under /slow it is a seat-like door (UNIT-136): each request is held for
SLOW seconds before the answer, and one whose caller goes away meanwhile
is recorded as withdrawn (GET /slow/requests).

Under /body it is a body's MCP door (UNIT-257) with one tool, speak_aloud,
that goes on speaking for SPEAK seconds or until it is cancelled; what it
was told to say and whether it was cut short is on GET /body/acts.

Under /restless it is both (UNIT-278): a model that never stops by itself, each
answer a call of look_around (GET /restless/requests), and a body whose one tool
that is, answering the same each time.

A request of the model "elder" is answered with its usage (UNIT-283), as by an
engine with a prefix cache: a message is a token, and those the request before
began with are cached."""

import base64
import hashlib
import json
import os
import select
import socket
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

REQUESTS = []
SLOW_REQUESTS = []
RESTLESS_REQUESTS = []
SLOW = 6
ACTS = []       # {"id", "text", "done", "cancelled"}
CANCELS = {}    # an act's JSON-RPC id -> the event that stops it
SPEAK = float(os.environ.get("SPEAK", "30"))


def summary(body):
    msgs = []
    for m in body["messages"]:
        content = m.get("content") or ""
        if isinstance(content, str):
            msgs.append({"role": m["role"], "texts": [content], "images": []})
            continue
        texts, images = [], []
        for p in content:
            if p["type"] == "text":
                texts.append(p["text"])
            elif p["type"] == "image_url":
                url = p["image_url"]["url"]
                head, _, data = url.partition(",")
                images.append({"head": head, "sha256": hashlib.sha256(base64.b64decode(data)).hexdigest()})
        msgs.append({"role": m["role"], "texts": texts, "images": images})
    return {"model": body["model"], "messages": msgs}


class Door(BaseHTTPRequestHandler):
    def do_GET(self):
        if self.path == "/health":
            self._json(200, {"status": "ok"})
        elif self.path == "/requests":
            self._json(200, REQUESTS)
        elif self.path == "/slow/requests":
            self._json(200, SLOW_REQUESTS)
        elif self.path == "/body/acts":
            self._json(200, ACTS)
        elif self.path == "/restless/requests":
            self._json(200, RESTLESS_REQUESTS)
        elif self.path in ("/body/mcp", "/restless/mcp"):
            self._json(405, {"error": "no stream of its own"})
        elif self.path == "/v1/model/info":
            # As LiteLLM answers it: one item per deployment; the group brain
            # takes pictures, so the brain sends it frames (CONTRACT §2.3).
            self._json(200, {"data": [{"model_name": "brain", "litellm_params": {"model": "openai/brain"},
                                       "model_info": {"id": "brain-1", "supports_vision": True}}]})
        else:
            self._json(404, {"error": "not found"})

    def _mcp(self):
        """MCP over streamable HTTP, as little of it as one tool needs."""
        call = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        method, params = call["method"], call.get("params") or {}
        if method == "notifications/cancelled":
            if params["requestId"] in CANCELS:
                CANCELS[params["requestId"]].set()
        if "id" not in call:
            self.send_response(202)
            self.send_header("Content-Length", "0")
            self.end_headers()
            return
        if method == "initialize":
            result = {"protocolVersion": params["protocolVersion"], "capabilities": {"tools": {}},
                      "serverInfo": {"name": "fake_body", "version": "0"}}
        elif method == "tools/list" and self.path == "/restless/mcp":
            result = {"tools": [{"name": "look_around", "description": "Look around.",
                                 "inputSchema": {"type": "object"}}]}
        elif method == "tools/call" and self.path == "/restless/mcp":
            result = {"content": [{"type": "text", "text": '{"asked": ["eye"]}'}]}
        elif method == "tools/list":
            result = {"tools": [{"name": "speak_aloud", "description": "Say it aloud.",
                                 "inputSchema": {"type": "object", "properties": {"text": {"type": "string"}},
                                                 "required": ["text"]}}]}
        elif method == "tools/call":
            act = {"id": call["id"], "text": params["arguments"]["text"], "done": False, "cancelled": False}
            stop = CANCELS[call["id"]] = threading.Event()
            ACTS.append(act)
            act["cancelled"] = stop.wait(SPEAK)
            act["done"] = True
            if act["cancelled"]:
                print("body: cut short", flush=True)
                return
            result = {"content": [{"type": "text", "text": "said"}]}
        else:
            result = {}
        self._json(200, {"jsonrpc": "2.0", "id": call["id"], "result": result})

    def do_POST(self):
        if self.path in ("/body/mcp", "/restless/mcp"):
            self._mcp()
            return
        if self.path not in ("/v1/chat/completions", "/restless/v1/chat/completions", "/slow/v1/chat/completions"):
            self._json(404, {"error": "not found"})
            return
        body = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        s = summary(body)
        if self.path.startswith("/restless/"):
            RESTLESS_REQUESTS.append(s)
            print(f"restless model: {len(s['messages'])} messages; it looks around", flush=True)
            self._json(200, {"choices": [{"index": 0, "message": {"role": "assistant", "content": "", "tool_calls": [
                {"id": f"call_{len(RESTLESS_REQUESTS)}", "type": "function",
                 "function": {"name": "look_around", "arguments": "{}"}}]}}]})
            return
        if self.path.startswith("/slow/"):
            s["withdrawn"] = False
            SLOW_REQUESTS.append(s)
            if self._caller_left(SLOW):
                s["withdrawn"] = True
                print(f"slow model: a request of {len(s['messages'])} messages withdrawn", flush=True)
                return
        else:
            REQUESTS.append(s)
        last = s["messages"][-1]
        answer = "I was given: " + " | ".join(last["texts"]) + f" and {len(last['images'])} picture(s)."
        print(f"model: {len(s['messages'])} messages; answered: {answer}", flush=True)
        out = {"choices": [{"index": 0, "message": {"role": "assistant", "content": answer}}]}
        if s["model"] == "elder":
            before = [r["messages"] for r in REQUESTS[:-1] if r["model"] == "elder"][-1:] or [[]]
            shared = 0
            for a, b in zip(before[0], s["messages"]):
                if a != b:
                    break
                shared += 1
            n = len(s["messages"])
            out["usage"] = {"prompt_tokens": n, "completion_tokens": 1, "total_tokens": n + 1,
                            "prompt_tokens_details": {"cached_tokens": shared}}
        self._json(200, out)

    def _caller_left(self, seconds):
        """Holds the request for seconds; true when the caller closed it meanwhile."""
        until = time.monotonic() + seconds
        while time.monotonic() < until:
            r, _, _ = select.select([self.connection], [], [], 0.1)
            if r:
                try:
                    if self.connection.recv(1, socket.MSG_PEEK) == b"":
                        return True
                except OSError:
                    return True
        return False

    def _json(self, code, obj):
        raw = json.dumps(obj).encode()
        self.send_response(code)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(raw)))
        self.end_headers()
        self.wfile.write(raw)

    def log_message(self, *_):
        pass


ThreadingHTTPServer(("0.0.0.0", 8000), Door).serve_forever()
