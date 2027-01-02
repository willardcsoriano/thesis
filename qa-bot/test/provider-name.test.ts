// The page does not say which company's model answers (#688): not in a file
// of the page, not in its tags or headers, and not in anything the server
// sends back, a status message or an error among them. It does say that
// questions go to an outside service, and that stays.
//
// Not covered, on purpose: the text the bot quotes from the thesis documents,
// which name tools and models as their subject, and what the model itself
// writes in an answer.

import Anthropic from "@anthropic-ai/sdk";
import { readdirSync, readFileSync } from "node:fs";
import { join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { AnswerStream, OpenStream } from "../src/answer.js";
import { createApp, type Env } from "../src/app.js";
import type { Corpus } from "../src/corpus.js";
import { MODEL } from "../src/prompt.js";

const PROVIDER = /anthropic|claude/i;

/** The name with a little of what surrounds it, or null. */
function found(text: string): string | null {
  const match = PROVIDER.exec(text);
  return match ? text.slice(Math.max(0, match.index - 40), match.index + 60) : null;
}

const botDir = fileURLToPath(new URL("..", import.meta.url));

function filesUnder(folder: string): string[] {
  return readdirSync(join(botDir, folder), { recursive: true, withFileTypes: true })
    .filter((entry) => !entry.isDirectory())
    .map((entry) => relative(botDir, join(entry.parentPath, entry.name)))
    .filter((file) => !file.startsWith(join("src", "generated")))
    .sort();
}

// latin1 maps each byte to one character, so pictures are searched as they are.
const read = (file: string) => readFileSync(join(botDir, file), "latin1");

describe("the files a visitor is sent", () => {
  const sent = [...filesUnder("public"), "vercel.json"];

  it("include the page, its scripts and the headers", () => {
    expect(sent).toEqual(expect.arrayContaining(["public/index.html", "public/app.js", "public/manifest.webmanifest", "vercel.json"]));
  });

  it.each(sent)("%s", (file) => {
    expect(found(file), "in the file's name").toBeNull();
    expect(found(read(file))).toBeNull();
  });

  it("still say that questions leave the site", () => {
    expect(read("public/index.html")).toContain("Questions are sent to an external AI service and are not stored here.");
  });
});

// The server's code names the provider where it must: the package it imports,
// the types it uses, its comments. What matters is the text it can send, so
// every quoted string in it is read. The one that names the provider is the
// model's id, which goes to the provider with each question and to no
// visitor, as the tests of the routes below show.
describe("the strings in the server's code", () => {
  const code = [...filesUnder("src"), ...filesUnder("api")];
  const quoted = /"(?:[^"\\\n]|\\.)*"|'(?:[^'\\\n]|\\.)*'|`(?:[^`\\]|\\.)*`/g;

  /** The quoted strings of a file, without its imports and its comments. */
  function strings(file: string): string[] {
    const text = readFileSync(join(botDir, file), "utf8")
      .replace(/\/\*[\s\S]*?\*\//g, "")
      .split("\n")
      .filter((line) => !/^\s*(import|export)\b.*\bfrom\s+["']/.test(line) && !/^\s*\/\//.test(line))
      .map((line) => line.replace(/\s\/\/ .*$/, ""))
      .join("\n");
    return text.match(quoted) ?? [];
  }

  it("are read from the server's files", () => {
    expect(code).toEqual(expect.arrayContaining(["src/app.ts", "src/answer.ts", "src/prompt.ts", "api/[[...path]].ts"]));
    expect(strings("src/failure.ts")).toContain('"The model service is temporarily unavailable. Please try again shortly."');
  });

  it("name the provider only in the model's id", () => {
    const naming = code.flatMap((file) => strings(file).filter((s) => found(s)).map((s) => `${file}: ${s}`));
    expect(naming).toEqual([`src/prompt.ts: "${MODEL}"`]);
  });
});

describe("what the server sends back", () => {
  afterEach(() => vi.restoreAllMocks());

  const corpus: Corpus = {
    commit: "abcdef1234567890",
    dirty: false,
    builtAt: "2026-09-29T00:00:00.000Z",
    repoUrl: "https://github.com/example/thesis",
    chunks: [
      { id: "docs/safety-model.md#undo", path: "docs/safety-model.md", title: "Safety › Undo", anchor: "undo", paragraphs: ["Every mutating command records an undo path."] },
    ],
  };
  const env: Env = { ANTHROPIC_API_KEY: "test-key", ACCESS_CODE: "open sesame" };

  type Event = Anthropic.Beta.BetaRawMessageStreamEvent;
  const said: Event[] = [
    { type: "content_block_delta", index: 0, delta: { type: "text_delta", text: "Undo is recorded." } },
    { type: "content_block_stop", index: 0 },
  ];
  function stream(stopReason: Anthropic.Beta.BetaMessage["stop_reason"]): AnswerStream {
    return {
      async *[Symbol.asyncIterator]() {
        yield* said;
      },
      finalMessage: async () =>
        ({ stop_reason: stopReason, usage: { input_tokens: 100, output_tokens: 20 } }) as Anthropic.Beta.BetaMessage,
    };
  }
  /** A failure whose own text names the provider, as the real ones do. */
  const upstream = "Anthropic API error: claude is overloaded";
  const fails = (err: unknown): OpenStream => () => {
    throw err;
  };
  const refused = (err: unknown) => (): never => {
    throw err;
  };

  function post(body: string, code = "open sesame"): Request {
    return new Request("https://bot.test/api/ask", {
      method: "POST",
      headers: { "content-type": "application/json", "x-access-code": code, "x-vercel-forwarded-for": "203.0.113.9" },
      body,
    });
  }
  const question = JSON.stringify({ question: "how does undo work?" });

  const health = (code = "open sesame") => new Request("https://bot.test/api/health", { headers: { "x-access-code": code } });

  const cases: Record<string, { open?: OpenStream; check?: () => never; request?: Request; env?: Env; full?: boolean; status: number; has?: string }> = {
    "the build's details": { request: new Request("https://bot.test/api/meta"), status: 200, has: corpus.commit },
    "an unknown path": { request: new Request("https://bot.test/api/nope"), status: 404 },
    "the wrong method": { request: new Request("https://bot.test/api/ask"), status: 405 },
    "a server with no key": { env: {}, status: 503, has: "not configured" },
    "a wrong access code": { request: post(question, "guess"), status: 401 },
    "too many questions": { full: true, status: 429 },
    "a body too large": { request: post(JSON.stringify({ question: "x".repeat(200_000) })), status: 413 },
    "a body that is not JSON": { request: post("{not json"), status: 400 },
    "a request with no question": { request: post(JSON.stringify({ question: "" })), status: 400 },
    "an answer": { open: () => stream("end_turn"), status: 200, has: "Undo is recorded." },
    "nothing found": { request: post(JSON.stringify({ question: "zzzz qqqq" })), status: 200, has: '"text"' },
    "a refusal": { open: () => stream("refusal"), status: 200, has: '"notice"' },
    "an answer cut off": { open: () => stream("max_tokens"), status: 200, has: '"notice"' },
    "the provider refusing the key": { open: fails(new Anthropic.AuthenticationError(401, { error: { type: "authentication_error", message: upstream } }, upstream, new Headers())), status: 200, has: "out of service" },
    "the provider refusing permission": { open: fails(new Anthropic.PermissionDeniedError(403, { error: { type: "permission_error", message: upstream } }, upstream, new Headers())), status: 200, has: "out of service" },
    "the provider out of credit": { open: fails(new Anthropic.PaymentRequiredError(402, { error: upstream }, upstream, new Headers())), status: 200, has: "out of service" },
    "the health check, accepted": { request: health(), status: 200, has: '"ok":true' },
    "the health check, key refused": { request: health(), check: refused(new Anthropic.AuthenticationError(401, { error: { type: "authentication_error", message: upstream } }, upstream, new Headers({ "request-id": "req_claude_1" }))), status: 503, has: "key_refused" },
    "the health check, any other failure": { request: health(), check: refused(new Error(upstream)), status: 503, has: "unknown" },
    "the health check, a wrong access code": { request: health("guess"), status: 401 },
    "the provider's rate limit": { open: fails(new Anthropic.RateLimitError(429, { error: upstream }, upstream, new Headers())), status: 200, has: '"error"' },
    "the provider overloaded": { open: fails(new Anthropic.APIError(529, { error: upstream }, upstream, new Headers())), status: 200, has: '"error"' },
    "the provider failing": { open: fails(new Anthropic.InternalServerError(500, { error: upstream }, upstream, new Headers())), status: 200, has: '"error"' },
    "the provider refusing the request": { open: fails(new Anthropic.BadRequestError(400, { error: upstream }, upstream, new Headers())), status: 200, has: '"error"' },
    "the provider unreachable": { open: fails(new Anthropic.APIConnectionError({ message: upstream })), status: 200, has: '"error"' },
    "any other failure": { open: fails(new Error(upstream)), status: 200, has: '"error"' },
  };

  it.each(Object.keys(cases))("%s", async (name) => {
    const tc = cases[name]!;
    const app = createApp({
      corpus,
      openStream: () => tc.open ?? (() => stream("end_turn")),
      checkProvider: async () => (tc.check ?? (() => undefined))(),
      rateLimiter: tc.full ? { allow: () => false } : undefined,
    });
    vi.spyOn(console, "log").mockImplementation(() => {});
    const res = await app.fetch(tc.request ?? post(question), tc.env ?? env);
    const body = await res.text();
    // The case is the one it says it is, or it shows nothing.
    expect(res.status, body).toBe(tc.status);
    if (tc.has) expect(body).toContain(tc.has);
    expect(found(body), "in the body").toBeNull();
    expect(found([...res.headers].flat().join("\n")), "in the headers").toBeNull();
  });
});
