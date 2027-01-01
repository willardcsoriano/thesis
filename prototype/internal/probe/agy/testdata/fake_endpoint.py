"""A scripted Gemini API endpoint for the Antigravity CLI:
fake_endpoint.py PORT LOG KEY [PLAN].

The script is the prompt itself, one step per line, so the same endpoint drives
a main conversation and a subagent (whose prompt the main one writes):

  RUN:<command>          one run_command call, run in the sandbox's HOME
  CALL:<tool> <json>     a call of any tool with these arguments
  SAY:<a>|<b>|...        a reply streamed in these pieces
  ERR:<status> <NAME>    the request fails with this HTTP status
  ONCE:<status> <NAME>   the same, once: later requests pass over this line
  EMPTY:                 a 200 reply with no candidate, so no model content

Each request answers the next step after the calls already made for the newest
user message; past the last step the reply is "done". A request without tools
(1.4.0 made one to title a conversation) gets "title". Each request is logged as one JSON
line with its path and whether its API key header carried KEY, the made-up key
the test gave the driver: "sent", "other" for a different value, "none" without
the header. No header value is written.

With PLAN, the folder offline_bwrap.py describes, it stands for what a plan
sign-in talks to instead, and KEY is the access token the requests' bearer
header should carry. The plan's API (/v1internal:...) is served over plain
http, with the same script, and it is also the proxy: a CONNECT to one of
Google's sign-in hosts is answered here, over TLS with PLAN's certificate,
with the account's address (PLAN/address) and a new access token for a
refresh or a new sign-in (PLAN/renewed). The shapes are the least the installed CLI was
observed to accept, with field names the binary's strings hold; no real reply
was seen.
"""

import gzip
import hmac
import json
import ssl
import sys
import time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

PORT, LOG, KEY = int(sys.argv[1]), sys.argv[2], sys.argv[3]
PLAN = sys.argv[4] if len(sys.argv) > 4 else None

SIGN_IN_HOSTS = ("www.googleapis.com", "oauth2.googleapis.com")

STEPS = ("RUN:", "CALL:", "SAY:", "ERR:", "ONCE:", "EMPTY:")
FAILED = set()  # the ONCE lines that have failed their request
TIER = {"id": "free-tier", "name": "Fake", "isDefault": True}
# The answers to the plan API's calls that are not model requests; any other
# call is answered {}.
PLAN_REPLIES = {
    # Without a paid tier 1.6.7's `login` ends "no plan found".
    "loadCodeAssist": {"currentTier": TIER, "allowedTiers": [TIER], "cloudaicompanionProject": "fake-project",
                       "paidTier": {"id": "g1-pro-tier", "name": "Fake Plan"}},
    "fetchAvailableModels": {
        "models": {"gemini-fake-low": {
            "displayName": "Fake Low", "model": "MODEL_PLACEHOLDER_M1", "apiProvider": "API_PROVIDER_GOOGLE_GEMINI",
            "maxTokens": 100000, "maxOutputTokens": 8000, "quotaInfo": {"remainingFraction": 1}}},
        "defaultAgentModelId": "gemini-fake-low",
        "agentModelSorts": [{"displayName": "Recommended", "groups": [{"modelIds": ["gemini-fake-low"]}]}],
    },
}


def plan_file(name):
    with open(PLAN + "/" + name) as f:
        return f.read().strip()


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
            steps = [s for s in script(text) if s.startswith(STEPS) and s not in FAILED]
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
    host = ""  # the name a CONNECT tunnel was opened to

    def log_message(self, *args):
        pass

    def record(self):
        if PLAN is None:
            sent = self.headers.get("x-goog-api-key")
        else:
            sent = self.headers.get("Authorization")
            sent = sent and sent.removeprefix("Bearer ")
        with open(LOG, "a") as f:
            f.write(json.dumps({"method": self.command, "path": self.host + self.path, "key": key_seen(sent)}) + "\n")

    def body(self):
        if self.headers.get("Transfer-Encoding") == "chunked":
            data = b""
            while size := int(self.rfile.readline().split(b";")[0].strip() or b"0", 16):
                data += self.rfile.read(size)
                self.rfile.readline()
            self.rfile.readline()
        else:
            data = self.rfile.read(int(self.headers.get("Content-Length") or 0))
        if self.headers.get("Content-Encoding") == "gzip":
            data = gzip.decompress(data)
        return data

    def reply(self, value):
        self.send(200, "application/json", json.dumps(value).encode())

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
        host = self.path.rpartition(":")[0]
        if PLAN is None or host not in SIGN_IN_HOSTS:
            return self.fail(403, "PERMISSION_DENIED")
        self.send_response(200, "Connection established")
        self.end_headers()
        tls = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
        tls.minimum_version = ssl.TLSVersion.TLSv1_2
        tls.load_cert_chain(PLAN + "/leaf.pem", PLAN + "/leaf.key")
        tunnel = type("Tunnel", (Handler,), {"host": host})
        tunnel(tls.wrap_socket(self.connection, server_side=True), self.client_address, self.server)
        self.close_connection = True

    def do_GET(self):
        self.record()
        if self.host == "www.googleapis.com" and "userinfo" in self.path:
            return self.reply({"id": "000000000000000000000", "email": plan_file("address"), "name": "Madeup Person"})
        self.fail(404, "NOT_FOUND")

    def do_POST(self):
        data = self.body()
        self.record()
        if self.host:
            if self.host != "oauth2.googleapis.com" or not self.path.startswith("/token"):
                return self.fail(404, "NOT_FOUND")
            token = {"access_token": plan_file("renewed"), "expires_in": 3599, "token_type": "Bearer"}
            if b"authorization_code" in data:  # a new sign-in, not a renewal
                token["refresh_token"] = "1//made-up-exchanged-token-0123456789-abcdefghij"  # secrets-allow: made up for the test
            return self.reply(token)
        body = json.loads(data or b"{}")
        if "enerateContent" not in self.path:
            if PLAN is None or not self.path.startswith("/v1internal:"):
                return self.fail(404, "NOT_FOUND")
            return self.reply(PLAN_REPLIES.get(self.path.partition(":")[2], {}))
        if PLAN is not None:
            body = body.get("request", {})
        # Replies that arrived at once made 1.4.0 drop the last steps from its
        # stream (NOTES.md, "Known gaps"); no real model answers that fast.
        time.sleep(0.3)
        step = next_step(body.get("contents", [])) if body.get("tools") else "SAY:title"
        kind, _, rest = (step or "SAY:done").partition(":")
        if kind == "ONCE":
            FAILED.add(step)
        if kind in ("ERR", "ONCE"):
            status, _, name = rest.partition(" ")
            return self.fail(int(status), name)
        if kind == "RUN":
            parts = [call("run_command", {"CommandLine": rest, "WaitMsBeforeAsync": 8000, "toolSummary": "run"})]
        elif kind == "EMPTY":
            parts = []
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
        if not parts:
            event = {"candidates": [], "modelVersion": "fake-model-1", "responseId": "r"}
            if PLAN is not None:
                event = {"response": event, "traceId": "t"}
            self.wfile.write(("data: " + json.dumps(event) + "\r\n\r\n").encode())
        for i, part in enumerate(parts):
            if i:
                # Pieces that arrive together are joined before the CLI streams
                # them, and a reply split over lines is what redaction needs
                # testing against.
                time.sleep(0.5)
            candidate = {"content": {"role": "model", "parts": [part]}, "index": 0}
            if i == len(parts) - 1:
                candidate["finishReason"] = "STOP"
            event = {"candidates": [candidate], "modelVersion": "fake-model-1", "responseId": "r"}
            if PLAN is not None:
                event = {"response": event, "traceId": "t"}
            self.wfile.write(("data: " + json.dumps(event) + "\r\n\r\n").encode())
            self.wfile.flush()


server = ThreadingHTTPServer(("127.0.0.1", PORT), Handler)
print("ready", flush=True)
server.serve_forever()
