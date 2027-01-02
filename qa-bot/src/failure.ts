// Sorts a failed call to the answering service into a class: what the
// operator's log says happened, and what the visitor is told to do about it.
//
// The class comes from the provider's error type and HTTP status and from the
// SDK's error class, never from the wording of a message, which can change.
// Nothing here reads the key, a header or the visitor's question, and the
// visitor's text never carries the provider's words or its name (#688).

import Anthropic from "@anthropic-ai/sdk";
import { NAME } from "./brand.js";

export const FAILURE_CLASSES = [
  /** 401: the key is wrong, revoked or expired. */
  "key_refused",
  /** 403: the key is known and may not do this. */
  "no_permission",
  /** 402, or the monthly spend cap: nothing is answered until the account is paid up or the cap lifts. */
  "no_credit",
  /** 429: too many requests or tokens for now. */
  "rate_limited",
  /** 529: the provider is turning work away. */
  "overloaded",
  /** Another 5xx: the provider failed. */
  "provider_error",
  /** 404: the provider does not have the model the bot names, or the key's account may not use it. */
  "model_unavailable",
  /** Another 4xx: the request itself is wrong (a parameter, its size). */
  "request_rejected",
  /** No answer in time, from the provider or on the way to it. */
  "timed_out",
  /** No connection to the provider. */
  "network",
  /** Anything else, a fault in the bot's own code included. */
  "unknown",
] as const;
export type FailureClass = (typeof FAILURE_CLASSES)[number];

/** What the visitor can do: nothing until the author acts, try again, ask differently. */
export type FailureKind = "down" | "retry" | "rejected" | "unknown";

/** One failure, as the operator's log records it. */
export interface Failure {
  class: FailureClass;
  /** The provider's HTTP status; null when no response came, or the failure came inside a stream. */
  status: number | null;
  /** The provider's error type, such as `authentication_error`. */
  type: string | null;
  /** The provider's id for the request, to look it up in the provider's console. */
  requestId: string | null;
  /** The start of the provider's own message. Only for a refused key or permission, where the cause is in its wording. */
  says?: string;
  /** The error's name, when it is not the SDK's. */
  name?: string;
}

const BY_TYPE: Record<string, FailureClass> = {
  authentication_error: "key_refused",
  permission_error: "no_permission",
  billing_error: "no_credit",
  rate_limit_error: "rate_limited",
  overloaded_error: "overloaded",
  api_error: "provider_error",
  timeout_error: "timed_out",
  invalid_request_error: "request_rejected",
  not_found_error: "model_unavailable",
  request_too_large: "request_rejected",
  conflict_error: "request_rejected",
};

function byStatus(status: number | null): FailureClass {
  if (status === null) return "unknown";
  if (status === 401) return "key_refused";
  if (status === 403) return "no_permission";
  if (status === 402) return "no_credit";
  if (status === 404) return "model_unavailable";
  if (status === 429) return "rate_limited";
  if (status === 408 || status === 504) return "timed_out";
  if (status === 529) return "overloaded";
  if (status >= 500) return "provider_error";
  if (status >= 400) return "request_rejected";
  return "unknown";
}

/** The provider's error code for a monthly spend cap, which answers 429 like a rate limit and does not pass with a wait. */
const SPEND_CAP = "enforced_spend_limit_reached";

const SAYS_LENGTH = 80;

/** The start of the provider's message, with anything shaped like a key taken out. */
function firstWords(message: string | null): string | undefined {
  if (!message) return undefined;
  const clean = message.replace(/sk-[\w-]+/g, "[key]").replace(/\s+/g, " ").trim();
  return clean.length > SAYS_LENGTH ? `${clean.slice(0, SAYS_LENGTH)}…` : clean;
}

export function classify(err: unknown): Failure {
  if (!(err instanceof Anthropic.APIError)) {
    return { class: "unknown", status: null, type: null, requestId: null, name: err instanceof Error ? err.name : typeof err };
  }
  const status = err.status ?? null;
  const type = err.type ?? null;
  const failure: Failure = { class: "unknown", status, type, requestId: err.requestID ?? null };
  if (err instanceof Anthropic.APIUserAbortError) return { ...failure, name: err.name };
  if (err instanceof Anthropic.APIConnectionTimeoutError) return { ...failure, class: "timed_out" };
  if (err instanceof Anthropic.APIConnectionError) return { ...failure, class: "network" };

  // The status first: it is what the provider answered. The type decides when
  // there is none, which is a failure sent inside a stream that began with 200.
  failure.class = status === null ? (type === null ? "unknown" : (BY_TYPE[type] ?? "unknown")) : byStatus(status);
  if (failure.class === "rate_limited" && err.errorCode === SPEND_CAP) failure.class = "no_credit";
  if (failure.class === "key_refused" || failure.class === "no_permission") {
    const says = firstWords(err.apiMessage);
    if (says) failure.says = says;
  }
  return failure;
}

const KINDS: Record<FailureClass, FailureKind> = {
  key_refused: "down",
  no_permission: "down",
  no_credit: "down",
  model_unavailable: "down",
  rate_limited: "retry",
  overloaded: "retry",
  provider_error: "retry",
  timed_out: "retry",
  network: "retry",
  request_rejected: "rejected",
  unknown: "unknown",
};

export const kindOf = (failure: FailureClass): FailureKind => KINDS[failure];

/** What the visitor sees: what to do, never the provider's text. */
export function visitorMessage(failure: FailureClass): string {
  if (failure === "rate_limited") return `${NAME} is busy right now. Please try again in a minute.`;
  switch (kindOf(failure)) {
    case "down":
      return `${NAME} is out of service and cannot answer questions right now. Trying again will not help: please tell the author.`;
    case "retry":
      return "The model service is temporarily unavailable. Please try again shortly.";
    case "rejected":
      return "This question could not be answered as it was sent, and asking it again the same way will not help. Try a shorter or simpler question; if it keeps happening, tell the author.";
    case "unknown":
      return "Something went wrong while answering. Please try again; if it keeps happening, tell the author.";
  }
}
