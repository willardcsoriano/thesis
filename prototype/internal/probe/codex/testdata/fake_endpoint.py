"""A fake Responses API endpoint, to run Codex with no provider, no real
credential and no internet (NOTES.md, "The test captures").

usage: python3 -I fake_endpoint.py PORT REQUEST_LOG [NAME=VALUE ...]

The log never holds a header or a token it was sent. A request's
"authorization" is the NAME whose "Bearer VALUE" the header equals, "none"
with no header, or "other"; a renewal's "refresh_token" is named the same way.

The newest user message scripts the replies, one line per model request:

  RUN:<command>                 an exec_command call of that command
  CALL:<name> <JSON arguments>  a function call; <namespace>.<name> names both
  CUSTOM:<name> <JSON string>   a custom tool call with that string as input
  ERR:<status> <error type>     refuse the request with that status and type
  QUOTA:                        fail the reply with code insufficient_quota

" ||| " between parts puts several calls in one reply. A request made after
the last line, or for a message with no such line, is answered "done".
"""
import hmac
import http.server
import json
import sys

SCRIPT = ("RUN:", "CALL:", "CUSTOM:", "ERR:", "QUOTA:")
KNOWN = dict(arg.split("=", 1) for arg in sys.argv[3:])


def name_of(received, scheme=""):
    """The NAME of the known value that received is, never received itself."""
    if received is None:
        return "none"
    for name, value in KNOWN.items():
        if hmac.compare_digest(str(received).encode(), (scheme + value).encode()):
            return name
    return "other"


def script(inp):
    """The lines of the newest user message and how many are used up."""
    users = [i for i, m in enumerate(inp) if m.get("type") == "message" and m.get("role") == "user"]
    if not users:
        return [], 0
    text = "".join(p.get("text", "") for p in inp[users[-1]].get("content", []))
    lines = [l for l in text.splitlines() if l.startswith(SCRIPT)]
    # Each reply with calls is followed by a run of their outputs.
    used, previous = 0, ""
    for m in inp[users[-1] + 1:]:
        kind = m.get("type", "")
        if kind.endswith("call_output") and not previous.endswith("call_output"):
            used += 1
        previous = kind
    return lines, used


def call(part, call_id):
    kind, _, rest = part.partition(":")
    if kind == "RUN":
        return {"type": "function_call", "name": "exec_command", "call_id": call_id,
                "arguments": json.dumps({"cmd": rest})}
    name, _, arguments = rest.partition(" ")
    if kind == "CALL":
        item = {"type": "function_call", "name": name, "arguments": arguments, "call_id": call_id}
    else:
        item = {"type": "custom_tool_call", "name": name, "input": json.loads(arguments), "call_id": call_id}
    if "." in name:
        item["namespace"], item["name"] = name.split(".", 1)
    return item


class Handler(http.server.BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def record(self, entry):
        entry["path"] = self.path
        entry["authorization"] = name_of(self.headers.get("Authorization"), "Bearer ")
        with open(sys.argv[2], "a") as log:
            log.write(json.dumps(entry) + "\n")

    def refuse(self, status, kind):
        body = json.dumps({"error": {"type": kind, "message": "made-up refusal"}}).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def do_GET(self):
        self.record({"method": "GET"})
        self.refuse(404, "not_found")

    def do_POST(self):
        raw = self.rfile.read(int(self.headers.get("Content-Length") or 0))
        if self.path.endswith("/oauth/token"):
            self.record({"method": "POST", "refresh_token": name_of(json.loads(raw).get("refresh_token"))})
            return self.refuse(401, "refresh_refused")
        if not self.path.endswith("/responses") or self.headers.get("Content-Encoding"):
            self.record({"method": "POST"})
            return self.refuse(404, "not_found")
        request = json.loads(raw)
        inp = request.get("input", [])
        # Code-mode models are sent their tools as an input item.
        tools = request.get("tools") or [t for m in inp if m.get("type") == "additional_tools" for t in m.get("tools", [])]
        self.record({"method": "POST", "model": request.get("model"),
                     "tools": [t.get("name") or t.get("type") for t in tools]})
        lines, used = script(inp)
        items, failed = [], None
        if used < len(lines):
            line = lines[used]
            if line.startswith("ERR:"):
                status, _, kind = line[4:].partition(" ")
                return self.refuse(int(status), kind or "made_up")
            if line.startswith("QUOTA:"):
                failed = {"code": "insufficient_quota", "message": "made-up refusal"}
            else:
                items = [call(part, "call_%d_%d" % (len(inp), n))
                         for n, part in enumerate(line.split(" ||| "))]
        if not items:
            items = [{"type": "message", "role": "assistant", "content": [{"type": "output_text", "text": "done"}]}]
        response_id = "resp_%d" % len(inp)
        self.send_response(200)
        self.send_header("Content-Type", "text/event-stream")
        self.end_headers()

        def send(event):
            self.wfile.write(("event: %s\ndata: %s\n\n" % (event["type"], json.dumps(event))).encode())

        send({"type": "response.created", "response": {"id": response_id}})
        if failed:
            send({"type": "response.failed", "response": {"id": response_id, "error": failed}})
            return
        for n, item in enumerate(items):
            send({"type": "response.output_item.done", "output_index": n, "item": item})
        send({"type": "response.completed", "response": {
            "id": response_id, "model": "fake-answered-1",
            "usage": {"input_tokens": 1, "output_tokens": 1, "total_tokens": 2}}})


server = http.server.ThreadingHTTPServer(("127.0.0.1", int(sys.argv[1])), Handler)
print("ready", flush=True)
server.serve_forever()
