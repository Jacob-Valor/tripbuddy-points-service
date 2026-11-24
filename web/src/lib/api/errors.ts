// The server's envelope error; screens branch on code and show message (never their own text for money errors).
// Status 0 is for failures raised by the client itself (a download that failed its checksum).
export class ApiError extends Error {
  constructor(
    readonly status: number,
    readonly code: string,
    message: string,
  ) {
    super(message);
  }
}

type Envelope = { success?: boolean; data?: unknown; error?: { code?: string; message?: string } };

// The one place a failed answer becomes an ApiError: the envelope's code and message, or HTTP_<status>
// and the status text when the body is not an envelope (a proxy's error page).
export function toApiError(res: { status: number; statusText: string }, body: unknown): ApiError {
  const e = (body as Envelope | null | undefined)?.error;
  return new ApiError(res.status, e?.code ?? `HTTP_${res.status}`, e?.message ?? res.statusText);
}

// readEnvelope is for plain fetch calls (tripbuddy-backend); the points client's answers go through unwrap.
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

// What a failed call says on screen: "CODE: message" for the server's answers.
export function errorText(e: unknown): string {
  return e instanceof ApiError ? `${e.code}: ${e.message}` : e instanceof Error ? e.message : String(e);
}
