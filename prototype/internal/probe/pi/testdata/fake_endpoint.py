"""A fake OpenAI-style chat-completions endpoint, to run Pi with no provider,
no credential and no internet (NOTES.md, "The test capture").

usage: python3 -I fake_endpoint.py PORT REQUEST_LOG

REQUEST_LOG gets one line per request (path, model, roles) and
REQUEST_LOG.bodies the whole request body.

The last user message scripts one reply. Each line "RUN:<command>" is a bash
tool call and each "CALL:<tool> <JSON arguments>" a call of that tool; all go
in one assistant message. A line "ERR:<status> <code>" refuses the request
with that HTTP status and error code, and "ERR:<status> type=<type>" with that
error type and no code, the envelope Kimi's API documents
(platform.kimi.ai/docs/api/errors). A request whose last message is a tool
result, or one with no such line, is answered with the text "done".
"""
import http.server
import json
import sys
import time


def text_of(message):
    content = message.get("content")
    if isinstance(content, str):
        return content
    return "".join(p.get("text", "") for p in content or [] if isinstance(p, dict))


def calls_in(text):
    for line in text.splitlines():
        if line.startswith("RUN:"):
            yield "bash", json.dumps({"command": line[4:]})
        elif line.startswith("CALL:"):
            name, _, arguments = line[5:].partition(" ")
            yield name, arguments


class Handler(http.server.BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def refuse(self, status, code):
        error = {"message": "made-up provider refusal"}
        if code.startswith("type="):
            error["type"] = code[5:]
        else:
            error["code"] = code
        body = json.dumps({"error": error}).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def do_POST(self):
        request = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        messages = request["messages"]
        entry = {"path": self.path, "model": request.get("model"), "roles": [m["role"] for m in messages]}
        if "provider" in request:  # OpenRouter's routing field
            entry["provider"] = request["provider"]
        with open(sys.argv[2], "a") as log:
            log.write(json.dumps(entry) + "\n")
        with open(sys.argv[2] + ".bodies", "a") as bodies:  # the whole request
            bodies.write(json.dumps(request) + "\n")
        last = text_of(messages[-1]) if messages[-1]["role"] == "user" else ""
        for line in last.splitlines():
            if line.startswith("ERR:"):
                status, _, code = line[4:].partition(" ")
                return self.refuse(int(status), code)
        calls = list(calls_in(last))
        if calls:
            delta = {"role": "assistant", "tool_calls": [
                {"index": i, "id": "call_%d_%d" % (len(messages), i), "type": "function",
                 "function": {"name": name, "arguments": arguments}}
                for i, (name, arguments) in enumerate(calls)]}
            finish = "tool_calls"
        else:
            delta, finish = {"role": "assistant", "content": "done"}, "stop"
        base = {"id": "chatcmpl-fake", "object": "chat.completion.chunk",
                "created": int(time.time()), "model": "fake-answered-1"}
        self.send_response(200)
        self.send_header("Content-Type", "text/event-stream")
        self.end_headers()
        for chunk in ({"choices": [{"index": 0, "delta": delta, "finish_reason": None}]},
                      {"choices": [{"index": 0, "delta": {}, "finish_reason": finish}]},
                      {"choices": [], "usage": {"prompt_tokens": 1, "completion_tokens": 1, "total_tokens": 2}}):
            self.wfile.write(b"data: " + json.dumps({**base, **chunk}).encode() + b"\n\n")
        self.wfile.write(b"data: [DONE]\n\n")


server = http.server.ThreadingHTTPServer(("127.0.0.1", int(sys.argv[1])), Handler)
print("ready", flush=True)
server.serve_forever()
