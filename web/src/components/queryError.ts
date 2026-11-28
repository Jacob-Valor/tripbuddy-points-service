import { errorText, isRefusal } from "../lib/api/errors";
import type { Translate } from "../lib/i18n";

// A refusal is the server answering "no": show its words (errorText) and offer no Retry, it would
// only say the same. Anything else is an outage: our message, with Retry.
export function describeQueryError(e: unknown, t: Translate): { message: string | null; retry: boolean } {
  if (isRefusal(e)) return { message: errorText(e, t), retry: false };
  return { message: null, retry: true };
}
