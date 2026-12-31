"""A fake Gemini API streamGenerateContent endpoint, to run Pi on its native
Google protocol with no provider, no credential and no internet (NOTES.md,
"The native Google protocol").

usage: python3 -I fake_google_endpoint.py PORT REQUEST_LOG MADE_UP_KEY

The last user text scripts one reply. Each line "RUN:<command>" is a bash
function call and each "CALL:<tool> <JSON arguments>" a call of that tool; all
go in one reply. A line "ERR:<name>" refuses the request with the REFUSALS
entry of that name, and "MID:<name>" answers with some text and then that
error inside the stream. A request whose last content is a function result, or
one with no such line, is answered with the text "done".

The log has one line per request: the request line's path as sent, the header
names, the headers whose value holds the made-up key, whether the path or the
body holds it, and what the request carried back. No header value is logged.

The refusal bodies are modelled on the google.rpc.Status error format, not
captured from Google; NOTES.md names what each was modelled from.
"""
import base64
import http.server
import json
import sys

PORT, LOG, KEY = int(sys.argv[1]), sys.argv[2], sys.argv[3]
ANSWERED = "gemini-fake-answered-1"


def quota(quota_id, delay):
    return {
        "code": 429,
        "message": "You exceeded your current quota, please check your plan and billing details.",
        "status": "RESOURCE_EXHAUSTED",
        "details": [
            {"@type": "type.googleapis.com/google.rpc.QuotaFailure", "violations": [{
                "quotaMetric": "generativelanguage.googleapis.com/generate_content_free_tier_requests",
                "quotaId": quota_id,
                "quotaValue": "20"}]},
            {"@type": "type.googleapis.com/google.rpc.RetryInfo", "retryDelay": delay},
        ],
    }


REFUSALS = {
    "key": {
        "code": 400,
        "message": "API key not valid. Please pass a valid API key.",
        "status": "INVALID_ARGUMENT",
        "details": [{"@type": "type.googleapis.com/google.rpc.ErrorInfo",
                     "reason": "API_KEY_INVALID", "domain": "googleapis.com"}],
    },
    "denied": {"code": 403, "message": "made-up: permission denied", "status": "PERMISSION_DENIED"},
    "model": {"code": 404, "message": "made-up: model not found", "status": "NOT_FOUND"},
    "minute": quota("GenerateRequestsPerMinutePerProjectPerModel-FreeTier", "45s"),
    "day": quota("GenerateRequestsPerDayPerProjectPerModel-FreeTier", "1s"),
    "bare": {"code": 429, "message": "Resource has been exhausted (e.g. check quota).",
             "status": "RESOURCE_EXHAUSTED"},
    "unavailable": {"code": 503, "message": "made-up: the model is overloaded", "status": "UNAVAILABLE"},
}


def parts_of(content):
    return content.get("parts") or []


def calls_in(text):
    for line in text.splitlines():
        if line.startswith("RUN:"):
            yield "bash", {"command": line[4:]}
        elif line.startswith("CALL:"):
            name, _, arguments = line[5:].partition(" ")
            yield name, json.loads(arguments)


def chunk(parts, finish=None):
    candidate = {"content": {"role": "model", "parts": parts}, "index": 0}
    if finish:
        candidate["finishReason"] = finish
    return {"candidates": [candidate], "modelVersion": ANSWERED, "responseId": "fake-response",
            "usageMetadata": {"promptTokenCount": 1, "candidatesTokenCount": 1, "totalTokenCount": 2}}


class Handler(http.server.BaseHTTPRequestHandler):
    def log_message(self, *args):
        pass

    def send(self, status, content_type, body):
        self.send_response(status)
        self.send_header("Content-Type", content_type)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def events(self, chunks):
        self.send(200, "text/event-stream",
                  b"".join(b"data: " + json.dumps(c).encode() + b"\r\n\r\n" for c in chunks))

    def do_POST(self):
        raw = self.rfile.read(int(self.headers["Content-Length"]))
        contents = json.loads(raw).get("contents", [])
        with open(LOG, "a") as log:
            log.write(json.dumps({
                "path": self.path,
                "headers": sorted(name.lower() for name in self.headers.keys()),
                "key_headers": sorted(name.lower() for name, value in self.headers.items() if KEY in value),
                "key_in_path": KEY in self.path,
                "key_in_body": KEY.encode() in raw,
                "roles": [c.get("role") for c in contents],
                "calls": [p["functionCall"]["name"] for c in contents for p in parts_of(c) if "functionCall" in p],
                "results": [p["functionResponse"]["name"] for c in contents for p in parts_of(c)
                            if "functionResponse" in p],
            }) + "\n")
        last = contents[-1] if contents else {}
        text = "".join(p.get("text", "") for p in parts_of(last)) if last.get("role") == "user" else ""
        for line in text.splitlines():
            if line.startswith("ERR:"):
                error = REFUSALS[line[4:]]
                return self.send(error["code"], "application/json; charset=UTF-8",
                                 json.dumps({"error": error}).encode())
            if line.startswith("MID:"):
                return self.events([chunk([{"text": "made-up partial answer"}]), {"error": REFUSALS[line[4:]]}])
        calls = list(calls_in(text))
        if calls:
            signature = base64.b64encode(b"made-up thought signature").decode()
            parts = [{"functionCall": {"name": name, "args": arguments, "id": "fc-%d-%d" % (len(contents), i)},
                      **({"thoughtSignature": signature} if i == 0 else {})}
                     for i, (name, arguments) in enumerate(calls)]
        else:
            parts = [{"text": "done"}]
        self.events([chunk(parts, "STOP")])


server = http.server.ThreadingHTTPServer(("127.0.0.1", PORT), Handler)
print("ready", flush=True)
server.serve_forever()
