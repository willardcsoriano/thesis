// After a deploy: is the new build the one at the bot's address, and does the
// provider accept the production key? A deploy used to report success with a
// key the provider refused, and the first sign was a visitor's failed
// question (#689).
//
//   npm run check:deployed
//
// It asks the deployed bot, not the provider: the key is stored on the host as
// a value no one can read back, this job included, so only the deployed
// function can try it. /api/health does that with one request for the list of
// models, which spends nothing. The route is behind the access code, which
// this reads from ACCESS_CODE or from the file `vercel pull` wrote, and never
// prints.

import { execFileSync } from "node:child_process";
import { existsSync, readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { parseEnv } from "node:util";
import { FAILURE_CLASSES, kindOf, type FailureClass } from "../src/failure.js";

export interface Check {
  /** The bot's address, ending in a slash. */
  address: string;
  /** The commit that was deployed. */
  commit: string;
  accessCode: string;
  fetch?: typeof fetch;
  /** How often to ask again while the address still serves another build, or the provider is busy. */
  tries?: number;
  waitMs?: number;
}

export type Verdict = { ok: true } | { ok: false; why: string };

const sleep = (ms: number) => new Promise((resolve) => setTimeout(resolve, ms));

/** The body as an object, or an empty one when it is not JSON. */
async function body(response: Response): Promise<Record<string, unknown>> {
  try {
    const value: unknown = await response.json();
    return value !== null && typeof value === "object" ? (value as Record<string, unknown>) : {};
  } catch {
    return {};
  }
}

const isClass = (value: unknown): value is FailureClass => FAILURE_CLASSES.includes(value as FailureClass);

export async function checkDeployed(check: Check): Promise<Verdict> {
  const ask = check.fetch ?? fetch;
  const tries = check.tries ?? 12;
  const waitMs = check.waitMs ?? 5000;

  // A new deployment takes over the address a little after the deploy command
  // returns, and not at all while the project is rolled back.
  let served = "no answer";
  for (let attempt = 1; ; attempt++) {
    try {
      const meta = await ask(`${check.address}api/meta`, { cache: "no-store" });
      const commit = (await body(meta)).commit;
      served = typeof commit === "string" && commit !== "" ? commit : `status ${meta.status}`;
    } catch {
      served = "no answer";
    }
    if (served === check.commit) break;
    if (attempt >= tries) {
      return {
        ok: false,
        why: `the address serves ${served}, not the deployed commit ${check.commit}: the new deployment does not have this address (after a rollback the host gives it only to a deployment that is promoted)`,
      };
    }
    await sleep(waitMs);
  }

  for (let attempt = 1; ; attempt++) {
    let response: Response;
    try {
      response = await ask(`${check.address}api/health`, { headers: { "x-access-code": check.accessCode }, cache: "no-store" });
    } catch {
      return { ok: false, why: "the deployed bot did not answer the health check" };
    }
    const answer = await body(response);
    if (response.status === 200 && answer.ok === true) return { ok: true };

    const failure = answer.failure;
    const passing = response.status === 429 || (isClass(failure) && kindOf(failure) === "retry");
    if (passing && attempt < tries) {
      await sleep(waitMs);
      continue;
    }
    if (response.status === 503 && isClass(failure)) {
      return { ok: false, why: `the provider does not accept the production key's request: ${failure} (provider status ${String(answer.status)})` };
    }
    if (response.status === 503) return { ok: false, why: "the deployed bot is not configured: the access code or the key is not set on the host" };
    if (response.status === 401) return { ok: false, why: "the access code this check has is not the deployed bot's" };
    if (response.status === 404) return { ok: false, why: "the deployed bot has no health check" };
    if (response.status === 429) return { ok: false, why: "the deployed bot kept answering that it is rate limited" };
    return { ok: false, why: `the health check answered status ${response.status}` };
  }
}

/** The address in the page's canonical link: the one place it is written. */
export function canonicalAddress(page: string): string {
  const all = [...page.matchAll(/<link rel="canonical" href="([^"]*)">/g)];
  if (all.length !== 1) throw new Error("the page does not have exactly one canonical link");
  return all[0]![1]!;
}

/** What the host's CLI writes in place of a value it stores as sensitive and cannot read back. */
const UNREADABLE = "[SENSITIVE]";

/** The access code from the environment, or from the production settings `vercel pull` saved; never logged. */
export function accessCode(env: Record<string, string | undefined>, pulledFile: string): string | null {
  if (env.ACCESS_CODE) return env.ACCESS_CODE;
  if (!existsSync(pulledFile)) return null;
  const pulled = parseEnv(readFileSync(pulledFile, "utf8")).ACCESS_CODE;
  return pulled && pulled !== UNREADABLE ? pulled : null;
}

async function main(): Promise<void> {
  const botDir = fileURLToPath(new URL("..", import.meta.url));
  const code = accessCode(process.env, `${botDir}.vercel/.env.production.local`);
  if (!code) {
    console.error(
      "check: not run: no access code. It is read from ACCESS_CODE, or from the production settings that `vercel pull` saves; a code stored on the host as sensitive is in neither, so add it as the ACCESS_CODE secret of this job's environment.",
    );
    process.exit(1);
  }
  const verdict = await checkDeployed({
    // BOT_ADDRESS points the check at another deployment, such as a preview or a stand-in.
    address: process.env.BOT_ADDRESS || canonicalAddress(readFileSync(`${botDir}public/index.html`, "utf8")),
    commit: execFileSync("git", ["rev-parse", "HEAD"], { cwd: botDir, encoding: "utf8" }).trim(),
    accessCode: code,
  });
  if (!verdict.ok) {
    console.error(`check: FAILED: ${verdict.why}`);
    process.exit(1);
  }
  console.log("check: the deployed bot is this commit, and the provider accepts its key");
}

if (process.argv[1] === fileURLToPath(import.meta.url)) await main();
