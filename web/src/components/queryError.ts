import { errorText, isRefusal } from "../lib/api/errors";

// A refusal is the server answering "no": show its words and offer no Retry, it would only say the
// same. Anything else is an outage: our message, with Retry.
export function describeQueryError(e: unknown): { message: string | null; retry: boolean } {
  if (isRefusal(e)) return { message: errorText(e), retry: false };
  return { message: null, retry: true };
}
