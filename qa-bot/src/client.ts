// The bot's Anthropic client. One place builds it, so that the production
// wiring (server.ts) and the tests that drive the real SDK use the same
// options.

import Anthropic, { type ClientOptions } from "@anthropic-ai/sdk";

/** What a test may replace: the network, and the retries around it. */
export type ClientOverrides = Pick<ClientOptions, "fetch" | "maxRetries">;

/**
 * Builds the client the bot answers with.
 *
 * Tracing is off. From 1.0 the SDK emits an OpenTelemetry span for each API
 * call, and sends the span's trace context with the request, whenever
 * something in the process has registered a tracer provider; a hosting runtime
 * can do that without the bot's code asking for it. The bot handles people's
 * questions and sends nothing about them that answering does not need, so it
 * does not leave this to what the host happens to register. Passing the option
 * also stops the client reading the `ANTHROPIC_OPEN_TELEMETRY*` variables, one
 * of which would put prompts and answers into spans.
 */
export function createClient(apiKey: string | undefined, overrides: ClientOverrides = {}): Anthropic {
  return new Anthropic({ ...overrides, apiKey, openTelemetry: false });
}

/** How long the key check waits for the provider: the function it runs in has a minute in all. */
const KEY_CHECK_TIMEOUT_MS = 15_000;

/**
 * Asks the provider for one entry of its list of models, with the key the
 * answers use. The request costs nothing, and a key the provider refuses is
 * refused here as it would be on a question. Throws what the client throws.
 */
export async function checkKey(apiKey: string | undefined, overrides: ClientOverrides = {}): Promise<void> {
  await createClient(apiKey, overrides).models.list({ limit: 1 }, { timeout: KEY_CHECK_TIMEOUT_MS });
}
