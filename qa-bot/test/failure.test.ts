// Every class of failure, driven through the production client (the real SDK)
// against a stand-in for the provider: what the operator's log records, and
// what the visitor is sent. A refused key once looked the same in both as a
// request the provider did not understand (#689), so each class is pinned by
// its own answer here, and two classes cannot be merged without a failure.

import { afterEach, describe, expect, it, vi } from "vitest";
import type { AnswerEvent, OpenStream } from "../src/answer.js";
import { createApp, type Env } from "../src/app.js";
import { NAME } from "../src/brand.js";
import { createClient } from "../src/client.js";
import type { Corpus } from "../src/corpus.js";
import { FAILURE_CLASSES, type Failure, type FailureClass, type FailureKind } from "../src/failure.js";

const corpus: Corpus = {
  commit: "abcdef1234567890",
  dirty: false,
  builtAt: "2026-09-29T00:00:00.000Z",
  repoUrl: "https://github.com/example/thesis",
  chunks: [
    { id: "docs/safety-model.md#undo", path: "docs/safety-model.md", title: "Safety › Undo", anchor: "undo", paragraphs: ["Every mutating command records an undo path."] },
  ],
};

const KEY = "made-up-key-for-this-test";
const QUESTION = "how does undo work, exactly?";
const env: Env = { ANTHROPIC_API_KEY: KEY, ACCESS_CODE: "open sesame" };
const REQUEST_ID = "req_made_up_689";

type Respond = (init?: RequestInit) => Response | Promise<Response>;

/** The provider's error answer: its envelope, its status, and its request id in a header. */
function refuses(status: number, type: string, error: Record<string, unknown> = {}): Respond {
  return () =>
    new Response(JSON.stringify({ type: "error", error: { type, message: `made-up words about ${type}`, ...error } }), {
      status,
      headers: { "content-type": "application/json", "request-id": REQUEST_ID },
    });
}

/** An answer that is not the provider's own, such as a gateway's page. */
const bare = (status: number): Respond => () => new Response("<html>no</html>", { status, headers: { "content-type": "text/html" } });

function sse(events: object[]): string {
  return events.map((e) => `event: ${(e as { type: string }).type}\ndata: ${JSON.stringify(e)}\n\n`).join("");
}

/** A stream that starts as an answer and then carries the provider's error event. */
const failsMidStream = (type: string): Respond => () =>
  new Response(
    sse([
      {
        type: "message_start",
        message: {
          id: "msg_1", type: "message", role: "assistant", model: "m", content: [],
          stop_reason: null, stop_sequence: null, usage: { input_tokens: 100, output_tokens: 0 },
        },
      },
      { type: "content_block_start", index: 0, content_block: { type: "text", text: "", citations: null } },
      { type: "content_block_delta", index: 0, delta: { type: "text_delta", text: "Undo is" } },
      { type: "error", error: { type, message: `made-up words about ${type}` } },
    ]),
    { status: 200, headers: { "content-type": "text/event-stream", "request-id": REQUEST_ID } },
  );

/** Never answers: the request ends only when the client gives up on it. */
const hangs: Respond = (init) =>
  new Promise<Response>((_, reject) => {
    init?.signal?.addEventListener("abort", () => reject(new DOMException("This operation was aborted", "AbortError")));
  });

const unreachable: Respond = () => Promise.reject(new TypeError("fetch failed"));

/** The production client with the network replaced, and no retries, so one request is one answer. */
function wire(respond: Respond): { open: OpenStream; requests: () => number } {
  let sent = 0;
  const client = createClient(KEY, {
    fetch: async (_input, init) => {
      sent++;
      return respond(init);
    },
    maxRetries: 0,
  });
  return { open: (params) => client.beta.messages.stream(params, { timeout: 200 }), requests: () => sent };
}

async function ask(open: OpenStream): Promise<{ events: AnswerEvent[]; log: string }> {
  const logged = vi.spyOn(console, "log").mockImplementation(() => {});
  const app = createApp({ corpus, openStream: () => open });
  const res = await app.fetch(
    new Request("https://bot.test/api/ask", {
      method: "POST",
      headers: { "content-type": "application/json", "x-access-code": "open sesame" },
      body: JSON.stringify({ question: QUESTION }),
    }),
    env,
  );
  expect(res.status).toBe(200);
  const events = (await res.text())
    .split("\n\n")
    .filter(Boolean)
    .map((frame) => JSON.parse(frame.replace(/^data: /, "")) as AnswerEvent);
  const lines = logged.mock.calls.map(([line]) => String(line)).filter((line) => line.includes('"event":"answer"'));
  expect(lines).toHaveLength(1);
  return { events, log: lines[0]! };
}

// What the visitor is told, written out here and not read from the code, so a
// change of wording is a change someone made on purpose.
const DOWN = `${NAME} is out of service and cannot answer questions right now. Trying again will not help: please tell the author.`;
const BUSY = `${NAME} is busy right now. Please try again in a minute.`;
const RETRY = "The model service is temporarily unavailable. Please try again shortly.";
const REJECTED =
  "This question could not be answered as it was sent, and asking it again the same way will not help. Try a shorter or simpler question; if it keeps happening, tell the author.";
const UNKNOWN = "Something went wrong while answering. Please try again; if it keeps happening, tell the author.";

interface Case {
  respond?: Respond;
  open?: OpenStream;
  want: Failure;
  kind: FailureKind;
  text: string;
  /** Requests the stand-in saw: none when the failure is the bot's own. */
  requests?: number;
}

const provider = (failure: FailureClass, status: number, type: string): Failure => ({ class: failure, status, type, requestId: REQUEST_ID });

const cases: Record<string, Case> = {
  "a refused key": {
    respond: refuses(401, "authentication_error", { message: "invalid x-api-key" }),
    want: { ...provider("key_refused", 401, "authentication_error"), says: "invalid x-api-key" },
    kind: "down",
    text: DOWN,
  },
  "a key refused by something in between": {
    respond: bare(401),
    want: { class: "key_refused", status: 401, type: null, requestId: null },
    kind: "down",
    text: DOWN,
  },
  "a key that may not do this": {
    respond: refuses(403, "permission_error", { message: "this key cannot use that model" }),
    want: { ...provider("no_permission", 403, "permission_error"), says: "this key cannot use that model" },
    kind: "down",
    text: DOWN,
  },
  "no credit": { respond: refuses(402, "billing_error"), want: provider("no_credit", 402, "billing_error"), kind: "down", text: DOWN },
  "the monthly spend cap": {
    respond: refuses(429, "rate_limit_error", { details: { error_code: "enforced_spend_limit_reached" } }),
    want: provider("no_credit", 429, "rate_limit_error"),
    kind: "down",
    text: DOWN,
  },
  "a rate limit": { respond: refuses(429, "rate_limit_error"), want: provider("rate_limited", 429, "rate_limit_error"), kind: "retry", text: BUSY },
  "a rate limit with a code this does not know": {
    respond: refuses(429, "rate_limit_error", { details: { error_code: "some_later_code" } }),
    want: provider("rate_limited", 429, "rate_limit_error"),
    kind: "retry",
    text: BUSY,
  },
  "the provider overloaded": { respond: refuses(529, "overloaded_error"), want: provider("overloaded", 529, "overloaded_error"), kind: "retry", text: RETRY },
  "no credit, found after the answer began": {
    respond: failsMidStream("billing_error"),
    want: { class: "no_credit", status: null, type: "billing_error", requestId: REQUEST_ID },
    kind: "down",
    text: DOWN,
  },
  "a failure of a type this does not know, after the answer began": {
    respond: failsMidStream("some_later_error"),
    want: { class: "unknown", status: null, type: "some_later_error", requestId: REQUEST_ID },
    kind: "unknown",
    text: UNKNOWN,
  },
  "a status this does not know": {
    respond: refuses(418, "some_later_error"),
    want: provider("request_rejected", 418, "some_later_error"),
    kind: "rejected",
    text: REJECTED,
  },
  "overloaded after the answer began": {
    respond: failsMidStream("overloaded_error"),
    want: { class: "overloaded", status: null, type: "overloaded_error", requestId: REQUEST_ID },
    kind: "retry",
    text: RETRY,
  },
  "the provider failing": { respond: refuses(500, "api_error"), want: provider("provider_error", 500, "api_error"), kind: "retry", text: RETRY },
  "a failure on the way to the provider": {
    respond: bare(503),
    want: { class: "provider_error", status: 503, type: null, requestId: null },
    kind: "retry",
    text: RETRY,
  },
  "a request the provider rejects": {
    respond: refuses(400, "invalid_request_error"),
    want: provider("request_rejected", 400, "invalid_request_error"),
    kind: "rejected",
    text: REJECTED,
  },
  "a model the provider does not have": {
    respond: refuses(404, "not_found_error"),
    want: provider("model_unavailable", 404, "not_found_error"),
    kind: "down",
    text: DOWN,
  },
  "a request too large": {
    respond: refuses(413, "request_too_large"),
    want: provider("request_rejected", 413, "request_too_large"),
    kind: "rejected",
    text: REJECTED,
  },
  "the provider timing out": { respond: refuses(504, "timeout_error"), want: provider("timed_out", 504, "timeout_error"), kind: "retry", text: RETRY },
  "no answer in time": { respond: hangs, want: { class: "timed_out", status: null, type: null, requestId: null }, kind: "retry", text: RETRY },
  "no connection": { respond: unreachable, want: { class: "network", status: null, type: null, requestId: null }, kind: "retry", text: RETRY },
  "a fault in the bot itself": {
    open: () => {
      throw new RangeError(`the bot's own fault, naming ${KEY}`);
    },
    want: { class: "unknown", status: null, type: null, requestId: null, name: "RangeError" },
    kind: "unknown",
    text: UNKNOWN,
    requests: 0,
  },
};

afterEach(() => vi.restoreAllMocks());

describe("a failed answer", () => {
  it.each(Object.keys(cases))("%s", async (name) => {
    const tc = cases[name]!;
    const wired = wire(tc.respond ?? (() => new Response("unused")));
    const { events, log } = await ask(tc.open ?? wired.open);

    expect(wired.requests(), "requests that reached the stand-in").toBe(tc.requests ?? 1);
    // The visitor: what to do, and which kind of failure it was.
    expect(events.slice(-2)).toEqual([{ type: "error", text: tc.text, kind: tc.kind }, { type: "done" }]);
    // The log: the class and the provider's own status, type and request id.
    expect((JSON.parse(log) as { failure?: Failure }).failure).toEqual(tc.want);
    // Neither holds the key or what the visitor asked.
    for (const sent of [log, JSON.stringify(events)]) {
      expect(sent).not.toContain(KEY);
      expect(sent).not.toContain(QUESTION);
    }
  });

  it("has a case for every class", () => {
    const covered = new Set(Object.values(cases).map((tc) => tc.want.class));
    expect([...covered].sort()).toEqual([...FAILURE_CLASSES].sort());
  });

  it("tells the visitor a different thing for each kind", () => {
    expect(new Set([DOWN, BUSY, RETRY, REJECTED, UNKNOWN]).size).toBe(5);
    // Only a fault that passes invites another try.
    expect(DOWN).toContain("will not help");
    expect(REJECTED).toContain("will not help");
    for (const text of [BUSY, RETRY]) expect(text).toMatch(/try again (in a minute|shortly)/);
  });

  it("never sends the visitor the provider's words", async () => {
    for (const tc of Object.values(cases)) {
      const { events } = await ask(tc.open ?? wire(tc.respond!).open);
      vi.restoreAllMocks();
      expect(JSON.stringify(events)).not.toMatch(/made-up words|x-api-key|req_made_up|anthropic|claude/i);
    }
  });

  it("keeps a key the provider quotes, and a long message, out of the log", async () => {
    const quoted = `the key sk-made-up-0123456789 is not valid for this workspace, ${"and more words ".repeat(20)}`;
    const { log } = await ask(wire(refuses(401, "authentication_error", { message: quoted })).open);
    const says = (JSON.parse(log) as { failure: Failure }).failure.says!;
    expect(says.startsWith("the key [key] is not valid for this workspace")).toBe(true);
    expect(says.length).toBeLessThanOrEqual(81);
    expect(log).not.toContain("sk-made-up");
  });

  it("records the provider's words only for a refused key or permission", async () => {
    for (const [name, tc] of Object.entries(cases)) {
      const expectSays = tc.want.class === "key_refused" || tc.want.class === "no_permission";
      if (!expectSays) expect(tc.want.says, name).toBeUndefined();
    }
    const { log } = await ask(wire(refuses(400, "invalid_request_error", { message: "the prompt said: " + QUESTION })).open);
    expect(log).not.toContain("the prompt said");
  });
});
