// The bot's client sends no tracing. A tracer provider and a propagator are
// registered the way a hosting runtime would register them, and the client
// from src/client.ts must then start no span and add no trace header. A plain
// SDK client under the same registration is the control: it does both, which
// shows that the registration here is one the SDK acts on.

import { readdirSync, readFileSync } from "node:fs";
import Anthropic from "@anthropic-ai/sdk";
import { type Context, propagation, type TextMapSetter, trace, TraceFlags } from "@opentelemetry/api";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { createClient } from "../src/client.js";
import { MODEL } from "../src/prompt.js";

const TRACE_HEADERS = ["traceparent", "tracestate", "baggage"];
const TRACEPARENT = "00-0af7651916cd43dd8448eb211c80319c-b7ad6b7169203331-01";

/** Span names the registered provider was asked for. */
let spans: string[];

beforeEach(() => {
  spans = [];
  const span = trace.wrapSpanContext({
    traceId: "0af7651916cd43dd8448eb211c80319c",
    spanId: "b7ad6b7169203331",
    traceFlags: TraceFlags.SAMPLED,
  });
  const tracer = {
    startSpan: (name: string) => {
      spans.push(name);
      return span;
    },
    startActiveSpan: () => {
      throw new Error("not used by the SDK");
    },
  };
  expect(trace.setGlobalTracerProvider({ getTracer: () => tracer })).toBe(true);
  expect(
    propagation.setGlobalPropagator({
      inject: (_context: Context, carrier: unknown, setter: TextMapSetter) => setter.set(carrier, "traceparent", TRACEPARENT),
      extract: (context: Context) => context,
      fields: () => ["traceparent"],
    }),
  ).toBe(true);
});

afterEach(() => {
  trace.disable();
  propagation.disable();
  vi.unstubAllEnvs();
});

function sse(events: object[]): string {
  return events.map((e) => `event: ${(e as { type: string }).type}\ndata: ${JSON.stringify(e)}\n\n`).join("");
}

const answer = sse([
  {
    type: "message_start",
    message: {
      id: "msg_1", type: "message", role: "assistant", model: MODEL, content: [],
      stop_reason: null, stop_sequence: null, usage: { input_tokens: 10, output_tokens: 0 },
    },
  },
  { type: "content_block_start", index: 0, content_block: { type: "text", text: "", citations: null } },
  { type: "content_block_delta", index: 0, delta: { type: "text_delta", text: "hello" } },
  { type: "content_block_stop", index: 0 },
  { type: "message_delta", delta: { stop_reason: "end_turn", stop_sequence: null }, usage: { output_tokens: 2 } },
  { type: "message_stop" },
]);

/** One question through the call the bot makes (src/server.ts); returns the request's headers. */
async function askOnce(build: (fetch: typeof globalThis.fetch) => Anthropic): Promise<Headers> {
  const seen: Headers[] = [];
  const fetch = async (_input: string | URL | Request, init?: RequestInit): Promise<Response> => {
    seen.push(new Headers(init?.headers));
    return new Response(answer, { status: 200, headers: { "content-type": "text/event-stream" } });
  };
  const stream = build(fetch).beta.messages.stream({
    model: MODEL,
    max_tokens: 64,
    messages: [{ role: "user", content: "a question nobody else should see" }],
  });
  const message = await stream.finalMessage();
  expect(message.content).toMatchObject([{ type: "text", text: "hello" }]);
  expect(seen).toHaveLength(1);
  return seen[0]!;
}

describe("the bot's client and tracing", () => {
  it("control: a plain SDK client traces under this registration", async () => {
    const headers = await askOnce((fetch) => new Anthropic({ apiKey: "test-key", fetch, maxRetries: 0 })); // secrets-allow: made up for the test
    expect(spans.length).toBeGreaterThan(0);
    expect(headers.get("traceparent")).toBe(TRACEPARENT);
  });

  it("starts no span and sends no trace header", async () => {
    const headers = await askOnce((fetch) => createClient("test-key", { fetch, maxRetries: 0 })); // secrets-allow: made up for the test
    expect(spans).toEqual([]);
    for (const name of TRACE_HEADERS) expect(headers.has(name)).toBe(false);
  });

  it("stays off whatever the tracing variables say", async () => {
    vi.stubEnv("ANTHROPIC_OPEN_TELEMETRY", "true");
    vi.stubEnv("ANTHROPIC_OPEN_TELEMETRY_PROPAGATION", "true");
    vi.stubEnv("ANTHROPIC_OPEN_TELEMETRY_TRACES_CONTENT_MODE", "content");
    const headers = await askOnce((fetch) => createClient("test-key", { fetch, maxRetries: 0 })); // secrets-allow: made up for the test
    expect(spans).toEqual([]);
    for (const name of TRACE_HEADERS) expect(headers.has(name)).toBe(false);
  });

  it("is the only place the bot builds a client", () => {
    const builders: string[] = [];
    for (const dir of ["src", "api"]) {
      const root = new URL(`../${dir}/`, import.meta.url);
      for (const entry of readdirSync(root, { recursive: true, withFileTypes: true })) {
        if (!entry.isFile() || !entry.name.endsWith(".ts")) continue;
        const path = `${entry.parentPath}/${entry.name}`;
        if (/new\s+Anthropic\w*\s*\(/.test(readFileSync(path, "utf8"))) builders.push(`${dir}/${entry.name}`);
      }
    }
    expect(builders).toEqual(["src/client.ts"]);
  });
});
