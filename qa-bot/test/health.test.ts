// GET /api/health, with the key check production makes (src/client.ts) driven
// through the real SDK against a stand-in for the provider. The route says
// whether the provider accepts the key, to someone who holds the access code
// and to no one else.

import { afterEach, describe, expect, it, vi } from "vitest";
import { createApp, type Env } from "../src/app.js";
import { checkKey } from "../src/client.js";
import type { Corpus } from "../src/corpus.js";
import type { Failure } from "../src/failure.js";

const corpus: Corpus = { commit: "abcdef1234567890", dirty: false, builtAt: "2026-09-29T00:00:00.000Z", repoUrl: null, chunks: [] };
const KEY = "made-up-key-for-this-test";
const CODE = "open sesame";
const env: Env = { ANTHROPIC_API_KEY: KEY, ACCESS_CODE: CODE };

interface Sent {
  method: string;
  url: URL;
  headers: Headers;
}

const models = () =>
  new Response(
    JSON.stringify({
      data: [{ type: "model", id: "some-model", display_name: "Some Model", created_at: "2026-01-01T00:00:00Z" }],
      has_more: false,
      first_id: "some-model",
      last_id: "some-model",
    }),
    { status: 200, headers: { "content-type": "application/json", "request-id": "req_ok" } },
  );

const refuses = (status: number, type: string) => () =>
  new Response(JSON.stringify({ type: "error", error: { type, message: "made-up words: invalid x-api-key" } }), {
    status,
    headers: { "content-type": "application/json", "request-id": "req_made_up_689" },
  });

/** The app as production wires it, with the provider replaced by `respond`. */
function setup(respond: () => Response, options: { full?: boolean } = {}) {
  const sent: Sent[] = [];
  const logged = vi.spyOn(console, "log").mockImplementation(() => {});
  const app = createApp({
    corpus,
    openStream: () => () => {
      throw new Error("no question is asked here");
    },
    checkProvider: (e) =>
      checkKey(e.ANTHROPIC_API_KEY, {
        fetch: async (input, init) => {
          sent.push({ method: init?.method ?? "GET", url: new URL(String(input)), headers: new Headers(init?.headers) });
          return respond();
        },
        maxRetries: 0,
      }),
    rateLimiter: options.full ? { allow: () => false } : undefined,
  });
  const lines = () => logged.mock.calls.map(([line]) => JSON.parse(String(line)) as { event: string; ok: boolean; failure?: Failure });
  return { app, sent, lines };
}

const get = (code?: string, method = "GET") =>
  new Request("https://bot.test/api/health", { method, headers: code === undefined ? {} : { "x-access-code": code } });

afterEach(() => vi.restoreAllMocks());

describe("GET /api/health", () => {
  it("asks the provider for its list of models, with the key, and says the key is accepted", async () => {
    const { app, sent, lines } = setup(models);
    const res = await app.fetch(get(CODE), env);
    expect(res.status).toBe(200);
    expect(await res.json()).toEqual({ ok: true, commit: corpus.commit });
    expect(res.headers.get("cache-control")).toBe("no-store");

    // One request, and one that cannot spend anything: a read of the model list.
    expect(sent).toHaveLength(1);
    expect(sent[0]!.method).toBe("GET");
    expect(sent[0]!.url.pathname).toBe("/v1/models");
    expect(sent[0]!.url.searchParams.get("limit")).toBe("1");
    expect([...sent[0]!.headers.values()].some((value) => value.includes(KEY))).toBe(true);
    expect(lines()).toEqual([{ event: "health", ok: true }]);
  });

  it.each([
    [401, "authentication_error", "key_refused"],
    [403, "permission_error", "no_permission"],
    [402, "billing_error", "no_credit"],
    [429, "rate_limit_error", "rate_limited"],
    [529, "overloaded_error", "overloaded"],
    [500, "api_error", "provider_error"],
  ])("answers 503 with the class when the provider answers %i", async (status, type, failure) => {
    const { app, sent, lines } = setup(refuses(status, type));
    const res = await app.fetch(get(CODE), env);
    const body = await res.text();
    expect(res.status).toBe(503);
    expect(JSON.parse(body)).toEqual({ ok: false, commit: corpus.commit, failure, status });
    expect(sent).toHaveLength(1);

    // The log has what the operator needs to look the failure up; the answer does not.
    const [line] = lines();
    expect(line).toMatchObject({ event: "health", ok: false, failure: { class: failure, status, type, requestId: "req_made_up_689" } });
    expect(body).not.toMatch(/req_made_up|made-up words|x-api-key/);
    for (const text of [body, JSON.stringify(line)]) expect(text).not.toContain(KEY);
  });

  it.each([
    ["no access code", get(), env, 401],
    ["a wrong access code", get("guess"), env, 401],
    ["an empty access code", get(""), env, 401],
    ["the key sent as the access code", get(KEY), env, 401],
    ["a server with no key", get(CODE), { ACCESS_CODE: CODE }, 503],
    ["a server with no access code", get(""), { ANTHROPIC_API_KEY: KEY }, 503],
  ])("tells nothing to %s, and does not ask the provider", async (_name, request, givenEnv, status) => {
    // The provider would refuse the key here; an answer that differed from the
    // one /api/ask gives would tell a stranger so.
    const { app, sent, lines } = setup(refuses(401, "authentication_error"));
    const res = await app.fetch(request, givenEnv);
    const body = await res.text();
    expect(res.status).toBe(status);
    expect(sent).toHaveLength(0);
    expect(lines()).toHaveLength(0);
    expect(body).not.toMatch(/key_refused|failure|"ok"/);

    const asked = await app.fetch(
      new Request("https://bot.test/api/ask", { method: "POST", headers: request.headers, body: JSON.stringify({ question: "hello" }) }),
      givenEnv,
    );
    expect([asked.status, await asked.text()]).toEqual([status, body]);
  });

  it("is rate limited like a question", async () => {
    const { app, sent } = setup(models, { full: true });
    expect((await app.fetch(get(CODE), env)).status).toBe(429);
    expect(sent).toHaveLength(0);
  });

  it("takes only GET", async () => {
    const { app, sent } = setup(models);
    expect((await app.fetch(get(CODE, "POST"), env)).status).toBe(405);
    expect(sent).toHaveLength(0);
  });

  it("is not there when the app was given no check", async () => {
    const app = createApp({ corpus, openStream: () => () => { throw new Error("unused"); } });
    expect((await app.fetch(get(CODE), env)).status).toBe(404);
  });
});
