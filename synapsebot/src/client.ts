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
