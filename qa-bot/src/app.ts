// The HTTP API as a Web-standard fetch handler, independent of the
// host: api/[[...path]].ts serves it on Vercel and dev/server.ts serves it
// locally.
//
//   GET  /api/meta    what the corpus was built from (no auth; nothing private)
//   POST /api/ask     { question, history } -> text/event-stream of AnswerEvents
//   GET  /api/health  whether the provider accepts the key, by a request that
//                     spends nothing; behind the access code like /api/ask, so
//                     that no one without it learns the bot's state
//
// Privacy: questions are sent to the Anthropic API to be answered and are not
// stored here. The log line per answer holds counts and cited section ids
// only, never the question text or anything about the visitor. The visitor's
// IP is used as the rate-limit key, in memory only, and nothing else.

import { answer, type AnswerEvent, type AnswerLog, type OpenStream } from "./answer.js";
import { NAME } from "./brand.js";
import { classify } from "./failure.js";
import type { Corpus } from "./corpus.js";
import type { RateLimiter } from "./rate-limit.js";
import { MAX_BODY_BYTES, parseAskRequest } from "./request.js";
import { SearchIndex } from "./search.js";

export interface Env {
  ANTHROPIC_API_KEY?: string;
  /** Shared passphrase for the class. Unset means closed: every question is refused. */
  ACCESS_CODE?: string;
}

export interface Deps {
  corpus: Corpus;
  openStream: (env: Env) => OpenStream;
  /**
   * Asks the provider something that costs nothing, with the key the answers
   * use, and throws what the provider's client throws when it is refused.
   * Without it /api/health is not served.
   */
  checkProvider?: (env: Env) => Promise<unknown>;
  rateLimiter?: RateLimiter;
}

/**
 * The visitor's address as the platform reports it. Vercel sets
 * x-vercel-forwarded-for itself and overwrites x-forwarded-for, so neither
 * can be forged by the client there.
 */
export function clientIp(headers: Headers): string {
  const forwarded = headers.get("x-vercel-forwarded-for") ?? headers.get("x-forwarded-for") ?? headers.get("x-real-ip");
  return forwarded?.split(",")[0]?.trim() || "unknown";
}

export function createApp({ corpus, openStream, checkProvider, rateLimiter }: Deps) {
  const index = new SearchIndex(corpus.chunks);

  /** The refusal for a request that may not go on, or null: configured, the right code, within the limit. */
  async function refusal(request: Request, env: Env): Promise<Response | null> {
    if (!env.ACCESS_CODE || !env.ANTHROPIC_API_KEY) {
      return json({ error: `${NAME} is not configured yet.` }, 503);
    }
    if (!(await sameSecret(request.headers.get("x-access-code") ?? "", env.ACCESS_CODE))) {
      return json({ error: "That access code is not right." }, 401);
    }
    if (rateLimiter && !rateLimiter.allow(clientIp(request.headers))) {
      return json({ error: "Too many questions at once. Please wait a minute." }, 429);
    }
    return null;
  }

  async function health(request: Request, env: Env, check: (env: Env) => Promise<unknown>): Promise<Response> {
    const refused = await refusal(request, env);
    if (refused) return refused;
    try {
      await check(env);
    } catch (err) {
      const failure = classify(err);
      console.log(JSON.stringify({ event: "health", ok: false, failure }));
      // The class and the status, for whoever holds the code; the provider's
      // own words and its request id stay in the log.
      return json({ ok: false, commit: corpus.commit, failure: failure.class, status: failure.status }, 503);
    }
    console.log(JSON.stringify({ event: "health", ok: true }));
    return json({ ok: true, commit: corpus.commit });
  }

  async function ask(request: Request, env: Env): Promise<Response> {
    const refused = await refusal(request, env);
    if (refused) return refused;

    const raw = await request.text();
    if (new TextEncoder().encode(raw).length > MAX_BODY_BYTES) return json({ error: "Request too large." }, 413);
    let body: unknown;
    try {
      body = JSON.parse(raw);
    } catch {
      return json({ error: "Body must be JSON." }, 400);
    }
    const parsed = parseAskRequest(body);
    if (!parsed.ok) return json({ error: parsed.error }, 400);

    const log: AnswerLog = { mode: parsed.value.mode, retrieved: 0, cited: [], stopReason: null, inputTokens: 0, outputTokens: 0 };
    const events = answer(openStream(env), index, corpus, parsed.value, log);
    return sse(events, () => console.log(JSON.stringify({ event: "answer", ...log })));
  }

  return {
    async fetch(request: Request, env: Env): Promise<Response> {
      const { pathname } = new URL(request.url);
      if (pathname === "/api/meta" && request.method === "GET") {
        return json({
          commit: corpus.commit,
          dirty: corpus.dirty,
          builtAt: corpus.builtAt,
          repoUrl: corpus.repoUrl,
        });
      }
      if (pathname === "/api/health" && checkProvider) {
        if (request.method !== "GET") return json({ error: "Use GET." }, 405);
        return health(request, env, checkProvider);
      }
      if (pathname === "/api/ask") {
        if (request.method !== "POST") return json({ error: "Use POST." }, 405);
        return ask(request, env);
      }
      return json({ error: "Not found." }, 404);
    },
  };
}

function sse(events: AsyncGenerator<AnswerEvent>, onFinish: () => void): Response {
  const encoder = new TextEncoder();
  let finished = false;
  const finish = () => {
    if (!finished) {
      finished = true;
      onFinish();
    }
  };
  const body = new ReadableStream<Uint8Array>({
    async pull(controller) {
      const next = await events.next();
      if (next.done) {
        finish();
        controller.close();
        return;
      }
      controller.enqueue(encoder.encode(`data: ${JSON.stringify(next.value)}\n\n`));
    },
    async cancel() {
      // The visitor closed the page: stop generating (and paying for) the answer.
      await events.return(undefined);
      finish();
    },
  });
  return new Response(body, {
    headers: {
      "content-type": "text/event-stream; charset=utf-8",
      "cache-control": "no-store",
      "x-content-type-options": "nosniff",
    },
  });
}

function json(value: unknown, status = 200): Response {
  return new Response(JSON.stringify(value), {
    status,
    headers: { "content-type": "application/json; charset=utf-8", "cache-control": "no-store" },
  });
}

/** Compares secrets in constant time by comparing fixed-length digests. */
async function sameSecret(given: string, expected: string): Promise<boolean> {
  const digest = async (s: string) =>
    new Uint8Array(await crypto.subtle.digest("SHA-256", new TextEncoder().encode(s)));
  const [a, b] = await Promise.all([digest(given), digest(expected)]);
  let diff = 0;
  for (let i = 0; i < a.length; i++) diff |= a[i]! ^ b[i]!;
  return diff === 0;
}
