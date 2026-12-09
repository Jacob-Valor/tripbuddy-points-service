import type { I18nKey, Translate } from "../i18n";

// The server's envelope error; screens branch on code and show message (never their own text for money errors).
// details carries the envelope's numbers (seconds_until_unlock, retry_after_seconds). Status 0 is for failures
// raised by the client itself (a download that failed its checksum).
export class ApiError extends Error {
  constructor(
    readonly status: number,
    readonly code: string,
    message: string,
    readonly details: Record<string, unknown> = {},
  ) {
    super(message);
  }
}

export type Envelope = {
  success?: boolean;
  data?: unknown;
  error?: { code?: string; message?: string; details?: Record<string, unknown> | null };
};

// The one place a failed answer becomes an ApiError: the envelope's code and message, or HTTP_<status>
// and the status text when the body is not an envelope (a proxy's error page).
export function toApiError(res: { status: number; statusText: string }, body: unknown): ApiError {
  const e = (body as Envelope | null | undefined)?.error;
  return new ApiError(res.status, e?.code ?? `HTTP_${res.status}`, e?.message ?? res.statusText, e?.details ?? {});
}

// readEnvelope is for plain fetch calls (the backend sign-in, identity's staff routes); the points client's answers go through unwrap.
export async function readEnvelope<T>(res: Response): Promise<T> {
  let body: Envelope = {};
  try {
    body = (await res.json()) as Envelope;
  } catch {
    // not JSON: toApiError falls back to the status
  }
  if (!res.ok || body.success === false) throw toApiError(res, body);
  return body.data as T;
}

// The one rule for "client versus server": a 4xx is the server answering "no" (not found, not
// allowed, too many requests): final, so it is shown with the server's words, never retried and
// offered no Retry. Anything else (5xx, no answer at all, a failure raised by the client) is an
// outage: retried, and shown with our own message and Retry.
export function isRefusal(e: unknown): e is ApiError {
  return e instanceof ApiError && e.status >= 400 && e.status < 500;
}

// Refusals staff clear by proving who they are again, not by changing anything on the screen: no
// TOTP in the sign-in (STAFF_REQUIRE_TOTP) or a sign-in older than the step-up window (ID13). The
// points client asks for the authenticator code on these and retries once; the text below is what
// stays on screen when that was cancelled or did not help.
const reauth: Partial<Record<string, I18nKey>> = { MFA_REQUIRED: "auth.mfaRequired", STEP_UP_REQUIRED: "auth.stepUpRequired" };

export function isReauthCode(code: string | undefined): boolean {
  return code !== undefined && reauth[code] !== undefined;
}

// What a failed call says on screen: our own words for the re-authentication refusals above,
// "CODE: message" for the server's other answers.
export function errorText(e: unknown, t: Translate): string {
  const again = e instanceof ApiError ? reauth[e.code] : undefined;
  if (again) return t(again);
  return e instanceof ApiError ? `${e.code}: ${e.message}` : e instanceof Error ? e.message : String(e);
}
