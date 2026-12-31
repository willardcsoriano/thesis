"""A scripted Gemini API endpoint for the Antigravity CLI: fake_endpoint.py PORT LOG KEY.

The script is the prompt itself, one step per line, so the same endpoint drives
a main conversation and a subagent (whose prompt the main one writes):

  RUN:<command>          one run_command call, run in the sandbox's HOME
  CALL:<tool> <json>     a call of any tool with these arguments
  SAY:<a>|<b>|...        a reply streamed in these pieces
  ERR:<status> <NAME>    the request fails with this HTTP status

Each request answers the next step after the calls already made for the newest
user message; past the last step the reply is "done". A request without tools
(the CLI's title generation) gets "title". Each request is logged as one JSON
line with its path and whether its API key header carried KEY, the made-up key
the test gave the driver: "sent", "other" for a different value, "none" without
the header. No header value is written.
"""

import hmac
import json
import sys
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

PORT, LOG, KEY = int(sys.argv[1]), sys.argv[2], sys.argv[3]


def key_seen(header):
    if header is None:
        return "none"
    return "sent" if hmac.compare_digest(header.encode(), KEY.encode()) else "other"


def script(text):
    """The prompt inside a user message, however the CLI wrapped it."""
    start, end = "<USER_REQUEST>\n", "\n</USER_REQUEST>"
    if not text.startswith(start):
        start, end = " content=", "\n</SYSTEM_MESSAGE>"
    _, _, rest = text.partition(start)
    return rest.partition(end)[0].split("\n")


def next_step(contents):
    # The newest user message that scripts anything. The CLI's own messages
    # (a subagent is idle) come after the prompt they belong to and script
    # nothing, so they are passed over; a user's prompt ends the search.
    for i in range(len(contents) - 1, -1, -1):
        if contents[i].get("role") == "user":
            text = "".join(p.get("text", "") for p in contents[i].get("parts", []))
            steps = [s for s in script(text) if s.startswith(("RUN:", "CALL:", "SAY:", "ERR:"))]
            if steps:
                made = sum("functionCall" in p for c in contents[i + 1:] for p in c.get("parts", []))
                return steps[made] if made < len(steps) else None
            if text.startswith("<USER_REQUEST>"):
                return None
    return None


def call(name, args):
    return {"functionCall": {"name": name, "args": args}}


class Handler(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def log_message(self, *args):
        pass

    def record(self):
        with open(LOG, "a") as f:
            f.write(json.dumps({"method": self.command, "path": self.path,
                                "key": key_seen(self.headers.get("x-goog-api-key"))}) + "\n")

    def send(self, status, ctype, data):
        self.send_response(status)
        self.send_header("Content-Type", ctype)
        self.send_header("Content-Length", str(len(data)))
        self.end_headers()
        self.wfile.write(data)

    def fail(self, status, name):
        error = {"code": status, "message": "scripted error", "status": name}
        self.send(status, "application/json", json.dumps({"error": error}).encode())

    def do_CONNECT(self):
        self.record()
        self.fail(403, "PERMISSION_DENIED")

    def do_GET(self):
        self.record()
        self.fail(404, "NOT_FOUND")

    def do_POST(self):
        body = json.loads(self.rfile.read(int(self.headers.get("Content-Length") or 0)) or b"{}")
        self.record()
        if "enerateContent" not in self.path:
            return self.fail(404, "NOT_FOUND")
        # Replies that arrive at once make the CLI drop the last steps from its
        # stream (NOTES.md, "Known gaps"); no real model answers that fast.
        time.sleep(0.3)
        step = next_step(body.get("contents", [])) if body.get("tools") else "SAY:title"
        kind, _, rest = (step or "SAY:done").partition(":")
        if kind == "ERR":
            status, _, name = rest.partition(" ")
            return self.fail(int(status), name)
        if kind == "RUN":
            parts = [call("run_command", {"CommandLine": rest, "Cwd": "/home/agent", "WaitMsBeforeAsync": 8000,
                                          "toolSummary": "run", "toolAction": "Running"})]
        elif kind == "CALL":
            name, _, args = rest.partition(" ")
            parts = [call(name, json.loads(args))]
        else:
            parts = [{"text": piece} for piece in rest.split("|")]
        self.send_response(200)
        self.send_header("Content-Type", "text/event-stream")
        self.send_header("Connection", "close")
        self.end_headers()
        self.close_connection = True
        for i, part in enumerate(parts):
            candidate = {"content": {"role": "model", "parts": [part]}, "index": 0}
            if i == len(parts) - 1:
                candidate["finishReason"] = "STOP"
            event = {"candidates": [candidate], "modelVersion": "fake-model-1", "responseId": "r"}
            self.wfile.write(("data: " + json.dumps(event) + "\r\n\r\n").encode())
            self.wfile.flush()


server = ThreadingHTTPServer(("127.0.0.1", PORT), Handler)
print("ready", flush=True)
server.serve_forever()
