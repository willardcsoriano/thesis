// Drives the real Anthropic client through a stubbed fetch, so an SDK upgrade
// that changes the request on the wire, the stream parsing, or the error
// classes fails here rather than in production. app.test.ts fakes the stream
// object itself and cannot see any of that.

import Anthropic from "@anthropic-ai/sdk";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { AnswerEvent, OpenStream } from "../src/answer.js";
import { createApp, type Env } from "../src/app.js";
import { NAME } from "../src/brand.js";
import type { Corpus } from "../src/corpus.js";

const corpus: Corpus = {
  commit: "abcdef1234567890",
  dirty: false,
  builtAt: "2026-09-29T00:00:00.000Z",
  repoUrl: "https://github.com/example/thesis",
  chunks: [
    { id: "README.md#overview", path: "README.md", title: "Readme › Overview", anchor: "overview", paragraphs: ["SynapseOS turns requests into commands."] },
    { id: "docs/safety-model.md#undo", path: "docs/safety-model.md", title: "Safety › Undo", anchor: "undo", paragraphs: ["Every mutating command records an undo path."] },
  ],
};

const env: Env = { ANTHROPIC_API_KEY: "test-key", ACCESS_CODE: "open sesame" };

interface Captured {
  url: string;
  headers: Headers;
  body: Record<string, unknown>;
}

function sse(events: object[]): string {
  return events.map((e) => `event: ${(e as { type: string }).type}\ndata: ${JSON.stringify(e)}\n\n`).join("");
}

const answerEvents = (stopReason: string) => [
  {
    type: "message_start",
    message: {
      id: "msg_1", type: "message", role: "assistant", model: "claude-sonnet-5-5", content: [],
      stop_reason: null, stop_sequence: null, usage: { input_tokens: 100, output_tokens: 0 },
    },
  },
  { type: "content_block_start", index: 0, content_block: { type: "text", text: "", citations: null } },
  { type: "content_block_delta", index: 0, delta: { type: "text_delta", text: "Undo is recorded" } },
  {
    type: "content_block_delta", index: 0,
    delta: {
      type: "citations_delta",
      citation: {
        type: "search_result_location", search_result_index: 1, source: "docs/safety-model.md",
        title: "Safety › Undo", cited_text: "Every mutating command records an undo path.",
        start_block_index: 0, end_block_index: 1,
      },
    },
  },
  { type: "content_block_stop", index: 0 },
  { type: "message_delta", delta: { stop_reason: stopReason, stop_sequence: null }, usage: { output_tokens: 20 } },
  { type: "message_stop" },
];

/**
 * The production wiring (src/server.ts) with the network replaced by `respond`,
 * and with retries off so each test sees exactly one request; production keeps
 * the SDK's default retries, which this does not exercise.
 */
function wire(respond: () => Response): { open: OpenStream; calls: Captured[] } {
  const calls: Captured[] = [];
  const fetch = async (input: string | URL | Request, init?: RequestInit): Promise<Response> => {
    calls.push({
      url: String(input),
      headers: new Headers(init?.headers),
      body: JSON.parse(String(init?.body)) as Record<string, unknown>,
    });
    return respond();
  };
  const client = new Anthropic({ apiKey: env.ANTHROPIC_API_KEY, fetch, maxRetries: 0 });
  return { open: (params) => client.beta.messages.stream(params), calls };
}

async function ask(open: OpenStream): Promise<AnswerEvent[]> {
  const app = createApp({ corpus, openStream: () => open });
  const res = await app.fetch(
    new Request("https://bot.test/api/ask", {
      method: "POST",
      headers: { "content-type": "application/json", "x-access-code": "open sesame", "x-vercel-forwarded-for": "203.0.113.9" },
      body: JSON.stringify({ question: "how does undo work?", history: [{ role: "user", text: "hi" }, { role: "assistant", text: "hello" }] }),
    }),
    env,
  );
  return (await res.text())
    .split("\n\n")
    .filter(Boolean)
    .map((frame) => JSON.parse(frame.replace(/^data: /, "")) as AnswerEvent);
}

const sseResponse = (stopReason: string) =>
  new Response(sse(answerEvents(stopReason)), { status: 200, headers: { "content-type": "text/event-stream" } });

const errorResponse = (status: number, type: string) =>
  new Response(JSON.stringify({ type: "error", error: { type, message: "upstream detail" } }), {
    status,
    headers: { "content-type": "application/json" },
  });

afterEach(() => vi.restoreAllMocks());

describe("the real SDK client, on the wire", () => {
  it("sends the request the API version expects and parses the stream", async () => {
    const { open, calls } = wire(() => sseResponse("end_turn"));
    const got = await ask(open);

    expect(got).toEqual([
      { type: "text", text: "Undo is recorded" },
      {
        type: "source", ref: 1, path: "docs/safety-model.md", title: "Safety › Undo",
        url: "https://github.com/example/thesis/blob/abcdef1234567890/docs/safety-model.md#undo",
      },
      { type: "cite", ref: 1 },
      { type: "done" },
    ]);

    expect(calls).toHaveLength(1);
    const [call] = calls;
    expect(new URL(call!.url).pathname).toBe("/v1/messages");
    expect(call!.headers.get("anthropic-beta")).toContain("server-side-fallback-2026-07-01");
    expect(call!.headers.get("authorization") ?? call!.headers.get("x-api-key")).toMatch(/test-key/);
    expect(call!.body).toMatchObject({ model: "claude-sonnet-5-5", stream: true, fallbacks: "default" });
    // Removed in API version 2026-10-21: a request carrying any of them is a 400.
    for (const key of ["temperature", "top_p", "top_k", "betas"]) expect(call!.body).not.toHaveProperty(key);
    // 2026-10-21 rejects non-empty `citations` on text blocks in user messages.
    const messages = call!.body.messages as { role: string; content: unknown }[];
    for (const m of messages.filter((m) => m.role === "user" && Array.isArray(m.content))) {
      for (const block of m.content as Record<string, unknown>[]) {
        expect(Array.isArray(block.citations) && block.citations.length > 0).toBe(false);
      }
    }
  });

  it("withdraws the answer when the parsed stop reason is a refusal", async () => {
    const { open } = wire(() => sseResponse("refusal"));
    expect((await ask(open)).map((e) => e.type)).toEqual(["text", "source", "cite", "reset", "notice", "done"]);
  });

  it.each([
    [429, "rate_limit_error", `${NAME} is busy right now. Please try again in a minute.`],
    [529, "overloaded_error", "The model service is temporarily unavailable. Please try again shortly."],
    [500, "api_error", "The model service is temporarily unavailable. Please try again shortly."],
    [400, "invalid_request_error", "Something went wrong while answering. Please try again; if it keeps happening, tell the author."],
  ])("maps an HTTP %i from the API to the visitor message", async (status, type, text) => {
    const logged = vi.spyOn(console, "log").mockImplementation(() => {});
    const { open, calls } = wire(() => errorResponse(status, type));
    expect(await ask(open)).toEqual([{ type: "error", text }, { type: "done" }]);
    // The catch-all message would also come from a request that never left, so
    // check the request went out and the SDK raised an APIError with this status.
    expect(calls).toHaveLength(1);
    const answerLog = logged.mock.calls.map(([line]) => JSON.parse(String(line)) as Record<string, unknown>).find((l) => l.event === "answer");
    expect(answerLog?.error).toBe(`api ${status}`);
  });
});
