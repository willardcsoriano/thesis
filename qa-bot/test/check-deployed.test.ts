// The check that runs after a deploy (dev/check-deployed.ts), against a
// stand-in for the deployed bot: the real app, whose key check goes through
// the real SDK to a stand-in for the provider. A deploy once reported success
// with a key the provider refused (#689); here that deploy fails, and says why.

import { execFile, execFileSync } from "node:child_process";
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from "node:fs";
import { createServer, type Server } from "node:http";
import type { AddressInfo } from "node:net";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { getRequestListener } from "@hono/node-server";
import { afterEach, describe, expect, it, vi } from "vitest";
import { accessCode, canonicalAddress, checkDeployed } from "../dev/check-deployed.js";
import { createApp, type Env } from "../src/app.js";
import { checkKey } from "../src/client.js";
import type { Corpus } from "../src/corpus.js";

const botDir = fileURLToPath(new URL("..", import.meta.url));
const KEY = "made-up-key-for-this-test";
const CODE = "made-up access code";
const COMMIT = "1111111111111111111111111111111111111111";
const OTHER = "2222222222222222222222222222222222222222";
const ADDRESS = "https://bot.test/";
const env: Env = { ANTHROPIC_API_KEY: KEY, ACCESS_CODE: CODE };

const accepted = () =>
  new Response(JSON.stringify({ data: [], has_more: false, first_id: null, last_id: null }), {
    status: 200,
    headers: { "content-type": "application/json" },
  });
const refuses = (status: number, type: string) => () =>
  new Response(JSON.stringify({ type: "error", error: { type, message: "made-up words" } }), {
    status,
    headers: { "content-type": "application/json", "request-id": "req_made_up" },
  });

/** A deployed bot: the app at `commit`, whose provider answers with `provider`. */
function deployed(commit: string, provider: () => Response, options: { health?: boolean } = {}) {
  const corpus: Corpus = { commit, dirty: false, builtAt: "2026-09-29T00:00:00.000Z", repoUrl: null, chunks: [] };
  const asked = { provider: 0, health: 0, meta: 0 };
  const app = createApp({
    corpus,
    openStream: () => () => {
      throw new Error("no question is asked here");
    },
    checkProvider:
      options.health === false
        ? undefined
        : (e) =>
            checkKey(e.ANTHROPIC_API_KEY, {
              fetch: async () => {
                asked.provider++;
                return provider();
              },
              maxRetries: 0,
            }),
  });
  const fetch = (async (input: string | URL | Request, init?: RequestInit) => {
    if (String(input).endsWith("/api/health")) asked.health++;
    if (String(input).endsWith("/api/meta")) asked.meta++;
    return app.fetch(new Request(input, init), env);
  }) as typeof globalThis.fetch;
  return { fetch, asked, app };
}

const check = (fetch: typeof globalThis.fetch, over: { accessCode?: string; tries?: number } = {}) =>
  checkDeployed({ address: ADDRESS, commit: COMMIT, accessCode: over.accessCode ?? CODE, fetch, tries: over.tries ?? 3, waitMs: 0 });

afterEach(() => vi.restoreAllMocks());

describe("the check after a deploy", () => {
  it("passes when the address serves the deployed commit and the provider accepts the key", async () => {
    vi.spyOn(console, "log").mockImplementation(() => {});
    const bot = deployed(COMMIT, accepted);
    expect(await check(bot.fetch)).toEqual({ ok: true });
    expect(bot.asked).toEqual({ provider: 1, health: 1, meta: 1 });
  });

  it.each([
    [401, "authentication_error", "key_refused"],
    [403, "permission_error", "no_permission"],
    [402, "billing_error", "no_credit"],
    [400, "invalid_request_error", "request_rejected"],
  ])("fails, and names the class, when the provider answers %i", async (status, type, failure) => {
    vi.spyOn(console, "log").mockImplementation(() => {});
    const bot = deployed(COMMIT, refuses(status, type));
    const verdict = await check(bot.fetch);
    expect(verdict).toEqual({ ok: false, why: `the provider does not accept the production key's request: ${failure} (provider status ${status})` });
    // A fault that will not pass is not asked about again.
    expect(bot.asked.provider).toBe(1);
  });

  it("asks again while the provider is busy, and passes once it answers", async () => {
    vi.spyOn(console, "log").mockImplementation(() => {});
    let calls = 0;
    const bot = deployed(COMMIT, () => (++calls < 3 ? refuses(529, "overloaded_error")() : accepted()));
    expect(await check(bot.fetch)).toEqual({ ok: true });
    expect(bot.asked.provider).toBe(3);
  });

  it("fails when the provider stays busy, and names that class", async () => {
    vi.spyOn(console, "log").mockImplementation(() => {});
    const bot = deployed(COMMIT, refuses(529, "overloaded_error"));
    const verdict = await check(bot.fetch);
    expect(verdict).toEqual({ ok: false, why: "the provider does not accept the production key's request: overloaded (provider status 529)" });
    expect(bot.asked.provider).toBe(3);
  });

  it("fails when the address still serves another build, and does not ask about the key", async () => {
    const bot = deployed(OTHER, accepted);
    const verdict = await check(bot.fetch);
    expect(verdict.ok).toBe(false);
    expect((verdict as { why: string }).why).toContain(`the address serves ${OTHER}, not the deployed commit ${COMMIT}`);
    // It asked as often as it was told to, and then gave up.
    expect(bot.asked).toEqual({ provider: 0, health: 0, meta: 3 });
  });

  it("waits for the new build to take over the address", async () => {
    vi.spyOn(console, "log").mockImplementation(() => {});
    const before = deployed(OTHER, accepted);
    const after = deployed(COMMIT, accepted);
    let metaCalls = 0;
    const fetch = (async (input: string | URL | Request, init?: RequestInit) => {
      if (String(input).endsWith("/api/meta") && ++metaCalls < 3) return before.fetch(input, init);
      return after.fetch(input, init);
    }) as typeof globalThis.fetch;
    expect(await check(fetch)).toEqual({ ok: true });
    expect(metaCalls).toBe(3);
  });

  it("says so when its access code is not the deployed bot's", async () => {
    const bot = deployed(COMMIT, refuses(401, "authentication_error"));
    const verdict = await check(bot.fetch, { accessCode: "another code" });
    expect(verdict).toEqual({ ok: false, why: "the access code this check has is not the deployed bot's" });
    // The bot told the check nothing about its key.
    expect(bot.asked.provider).toBe(0);
  });

  it("says so when the deployed bot is an older build with no health check", async () => {
    const bot = deployed(COMMIT, accepted, { health: false });
    expect(await check(bot.fetch)).toEqual({ ok: false, why: "the deployed bot has no health check" });
  });

  it("says so when the deployed bot has no key or code set", async () => {
    const bot = deployed(COMMIT, accepted);
    const fetch = (async (input: string | URL | Request, init?: RequestInit) =>
      bot.app.fetch(new Request(input, init), String(input).endsWith("/api/health") ? {} : env)) as typeof globalThis.fetch;
    expect(await check(fetch)).toEqual({
      ok: false,
      why: "the deployed bot is not configured: the access code or the key is not set on the host",
    });
  });

  it("fails when nothing answers", async () => {
    const down = (async () => {
      throw new TypeError("fetch failed");
    }) as typeof globalThis.fetch;
    const verdict = await check(down);
    expect(verdict.ok).toBe(false);
    expect((verdict as { why: string }).why).toContain("the address serves no answer");
  });

  it("fails when the health check answers something that is not its own", async () => {
    const bot = deployed(COMMIT, accepted);
    const fetch = (async (input: string | URL | Request, init?: RequestInit) =>
      String(input).endsWith("/api/health") ? new Response("<html>gateway</html>", { status: 502 }) : bot.fetch(input, init)) as typeof globalThis.fetch;
    expect(await check(fetch)).toEqual({ ok: false, why: "the health check answered status 502" });
  });

  it("does not take a 200 that is not the bot's own as a pass", async () => {
    const bot = deployed(COMMIT, accepted);
    const fetch = (async (input: string | URL | Request, init?: RequestInit) =>
      String(input).endsWith("/api/health") ? new Response("<html>welcome</html>", { status: 200 }) : bot.fetch(input, init)) as typeof globalThis.fetch;
    expect((await check(fetch)).ok).toBe(false);
  });

  it("never puts the access code or the key in what it says", async () => {
    vi.spyOn(console, "log").mockImplementation(() => {});
    const verdicts = [
      await check(deployed(COMMIT, refuses(401, "authentication_error")).fetch),
      await check(deployed(OTHER, accepted).fetch),
      await check(deployed(COMMIT, accepted).fetch, { accessCode: "another code" }),
    ];
    for (const verdict of verdicts) {
      const text = JSON.stringify(verdict);
      expect(text).not.toContain(CODE);
      expect(text).not.toContain("another code");
      expect(text).not.toContain(KEY);
    }
  });
});

describe("where the check gets the access code", () => {
  const dir = mkdtempSync(join(tmpdir(), "check-deployed-"));
  const file = join(dir, ".env.production.local");
  afterEach(() => rmSync(file, { force: true }));

  it("takes the environment's first", () => {
    writeFileSync(file, 'ACCESS_CODE="from the file"\n');
    expect(accessCode({ ACCESS_CODE: "from the environment" }, file)).toBe("from the environment");
  });

  it("reads the settings the host's CLI pulled", () => {
    writeFileSync(file, '# vercel-env-pull: made up\nOTHER="x"\nACCESS_CODE="two words"\n');
    expect(accessCode({}, file)).toBe("two words");
    expect(accessCode({ ACCESS_CODE: "" }, file)).toBe("two words");
  });

  it.each([
    ["a value the host will not read back", 'ACCESS_CODE="[SENSITIVE]"\n'],
    ["an empty value", 'ACCESS_CODE=""\n'],
    ["no such variable", 'OTHER="x"\n'],
  ])("has none for %s", (_name, content) => {
    writeFileSync(file, content);
    expect(accessCode({}, file)).toBeNull();
  });

  it("has none when nothing was pulled", () => {
    expect(accessCode({}, join(dir, "absent"))).toBeNull();
  });
});

describe("the address the check asks", () => {
  it("is the page's canonical link", () => {
    const address = canonicalAddress(readFileSync(join(botDir, "public/index.html"), "utf8"));
    expect(address).toMatch(/^https:\/\/[a-z0-9.-]+\/$/);
  });

  it("is refused when the page has no canonical link, or two", () => {
    expect(() => canonicalAddress("<html></html>")).toThrow();
    const link = '<link rel="canonical" href="https://a.test/">';
    expect(() => canonicalAddress(link + link)).toThrow();
  });
});

// The command the deploy job runs, as a process, against a stand-in that
// listens on a local port: its exit status is what fails the job.
describe("npm run check:deployed", () => {
  const head = execFileSync("git", ["rev-parse", "HEAD"], { cwd: botDir, encoding: "utf8" }).trim();
  let server: Server | undefined;

  afterEach(async () => {
    await new Promise((resolve) => (server ? server.close(resolve) : resolve(undefined)));
    server = undefined;
    vi.restoreAllMocks();
  });

  async function run(provider: () => Response, commit = head, code = CODE) {
    vi.spyOn(console, "log").mockImplementation(() => {});
    const bot = deployed(commit, provider);
    server = createServer(getRequestListener((request) => bot.app.fetch(request, env)));
    await new Promise<void>((resolve) => server!.listen(0, "127.0.0.1", resolve));
    const port = (server.address() as AddressInfo).port;
    return new Promise<{ status: number; out: string }>((resolve) => {
      execFile(
        process.execPath,
        ["--import", "tsx", "dev/check-deployed.ts"],
        { cwd: botDir, env: { PATH: process.env.PATH, BOT_ADDRESS: `http://127.0.0.1:${port}/`, ACCESS_CODE: code }, timeout: 60_000 },
        (error, stdout, stderr) => resolve({ status: error ? Number(error.code ?? -1) : 0, out: stdout + stderr }),
      );
    });
  }

  it("exits 0 when the key is accepted", async () => {
    const got = await run(accepted);
    expect(got.out).toContain("the provider accepts its key");
    expect(got.status).toBe(0);
  }, 90_000);

  it("exits 1 on a refused key, names the class, and prints neither the code nor the key", async () => {
    const got = await run(refuses(401, "authentication_error"));
    expect(got.out).toContain("check: FAILED: the provider does not accept the production key's request: key_refused (provider status 401)");
    expect(got.status).toBe(1);
    expect(got.out).not.toContain(CODE);
    expect(got.out).not.toContain(KEY);
  }, 90_000);
});
