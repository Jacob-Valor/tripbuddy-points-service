import { ApiError } from "../lib/api/errors";

// A 4xx is the server answering "no" (not found, not allowed): show its words and offer no
// Retry, it would only say the same. Anything else (5xx, no answer) is an outage: our message,
// with Retry.
export function describeQueryError(e: unknown): { message: string | null; retry: boolean } {
  if (e instanceof ApiError && e.status >= 400 && e.status < 500) return { message: `${e.code}: ${e.message}`, retry: false };
  return { message: null, retry: true };
}
