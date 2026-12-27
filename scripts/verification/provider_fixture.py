"""Deterministic OpenAI-compatible boundary used by the isolated verification stack.

This service supplies protocol responses through the production HTTP client. It
does not replace application code, persistence, queues, tools, or authorization.
Never expose this fixture on a public interface outside its disposable network.
"""

import argparse
import json
import threading
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer


class Observations:
    def __init__(self):
        self.lock = threading.Lock()
        self.requests = []
        self.attempts = {}
        self.side_effects = 0

    def add(self, request):
        messages = request.get("messages", [])
        user = next((m.get("content", "") for m in reversed(messages) if m.get("role") == "user"), "")
        with self.lock:
            self.attempts[user] = self.attempts.get(user, 0) + 1
            attempt = self.attempts[user]
            self.requests.append({
                "at": time.time(), "model": request.get("model"),
                "messages": messages, "tools": [t["function"]["name"] for t in request.get("tools", [])],
                "attempt": attempt,
            })
        return user, attempt

    def snapshot(self):
        with self.lock:
            return {"requests": list(self.requests), "side_effects": self.side_effects}


OBSERVATIONS = Observations()


def select_response(request, user):
    messages = request.get("messages", [])
    names = [t["function"]["name"] for t in request.get("tools", [])]
    last_user = max((i for i, m in enumerate(messages) if m.get("role") == "user"), default=-1)
    results = [m.get("content", "") for m in messages[last_user + 1:] if m.get("role") == "tool"]
    system = next((m.get("content", "") for m in messages if m.get("role") == "system"), "")
    if results:
        return None, "verified observation " + " | ".join(results) + " system=" + system
    if "[supervisor]" in user:
        name = next((n for n in names if n.startswith("delegate_to_")), None)
        if name:
            return (name, {"task": "[worker] calculate 6*7"}), None
    if "[rag]" in user and "rag_search" in names:
        return ("rag_search", {"query": "verification nebula copper lantern", "top_k": 3}), None
    if "[mcp]" in user:
        name = next((n for n in names if n.endswith("echo")), None)
        if name:
            return (name, {"text": "verification-mcp-echo"}), None
    if "[confirm]" in user:
        name = next((n for n in names if n.startswith("verify_confirm_")), None)
        if name:
            return (name, {"value": "verification-only"}), None
    if ("[calc]" in user or "[worker]" in user) and "calculator" in names:
        return ("calculator", {"expression": "6*7"}), None
    return None, "verified response " + user + " system=" + system


class Handler(BaseHTTPRequestHandler):
    server_version = "AegisVerificationFixture/1"

    def json_response(self, status, value):
        raw = json.dumps(value, ensure_ascii=False).encode("utf-8")
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(raw)))
        self.end_headers()
        self.wfile.write(raw)

    def do_GET(self):
        if self.path == "/healthz":
            self.json_response(200, {"status": "ready", "fixture": True})
        elif self.path == "/observations":
            self.json_response(200, OBSERVATIONS.snapshot())
        elif self.path == "/side-effect":
            with OBSERVATIONS.lock:
                OBSERVATIONS.side_effects += 1
            self.json_response(200, {"ok": True})
        else:
            self.json_response(404, {"error": "unknown fixture path"})

    def do_POST(self):
        if self.path == "/side-effect":
            self.rfile.read(int(self.headers.get("Content-Length", "0")))
            with OBSERVATIONS.lock:
                OBSERVATIONS.side_effects += 1
            self.json_response(200, {"ok": True})
            return
        if self.path != "/v1/chat/completions":
            self.json_response(404, {"error": "unknown fixture path"})
            return
        try:
            request = json.loads(self.rfile.read(int(self.headers.get("Content-Length", "0"))))
            user, attempt = OBSERVATIONS.add(request)
            call, content = select_response(request, user)
            if not request.get("stream"):
                message = {"role": "assistant", "content": content or ""}
                if call:
                    message["tool_calls"] = [self.tool_call(call)]
                self.json_response(200, {"choices": [{"message": message, "finish_reason": "tool_calls" if call else "stop"}],
                                         "usage": {"prompt_tokens": 12, "completion_tokens": 8, "total_tokens": 20}})
                return
            self.send_response(200)
            self.send_header("Content-Type", "text/event-stream")
            self.send_header("Cache-Control", "no-cache")
            self.end_headers()
            if "[api-error]" in user:
                self.frame({"error": {"message": "verification upstream error", "type": "verification_error", "code": "fixture_error"}})
                return
            if "[truncate]" in user:
                self.frame({"choices": [{"index": 0, "delta": {"content": "incomplete verification"}}]})
                return
            if call:
                tool_call = self.tool_call(call)
                tool_call["index"] = 0
                self.frame({"choices": [{"index": 0, "delta": {"tool_calls": [tool_call]}}]})
            else:
                slow = "[slow]" in user or ("[failover]" in user and attempt == 1)
                if slow:
                    self.frame({"choices": [{"index": 0, "delta": {"content": "verification stream started "}}]})
                    for _ in range(120):
                        time.sleep(0.25)
                        self.frame({"choices": [{"index": 0, "delta": {"content": "."}}]})
                for offset in range(0, len(content), 24):
                    self.frame({"choices": [{"index": 0, "delta": {"content": content[offset:offset + 24]}}]})
            self.frame({"choices": [{"index": 0, "delta": {}, "finish_reason": "tool_calls" if call else "stop"}]})
            self.frame({"choices": [], "usage": {"prompt_tokens": 12, "completion_tokens": 8, "total_tokens": 20}})
            self.wfile.write(b"data: [DONE]\n\n")
            self.wfile.flush()
        except (BrokenPipeError, ConnectionResetError):
            pass
        except (ValueError, KeyError, TypeError) as exc:
            self.log_error("invalid fixture request %s", exc)
            self.close_connection = True

    @staticmethod
    def tool_call(call):
        return {"id": "verify-call-1", "type": "function", "function": {"name": call[0], "arguments": json.dumps(call[1])}}

    def frame(self, value):
        self.wfile.write(("data: " + json.dumps(value, ensure_ascii=False) + "\n\n").encode("utf-8"))
        self.wfile.flush()


if __name__ == "__main__":
    parser = argparse.ArgumentParser()
    parser.add_argument("--port", type=int, default=8080)
    args = parser.parse_args()
    ThreadingHTTPServer(("0.0.0.0", args.port), Handler).serve_forever()
