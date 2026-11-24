// The server's envelope error; screens branch on code and show message (never their own text for money errors).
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

export async function readEnvelope<T>(res: Response): Promise<T> {
  let body: Envelope = {};
  try {
    body = (await res.json()) as Envelope;
  } catch {
    // not JSON (proxy error page): fall through to the status
  }
  if (!res.ok || body.success === false) {
    throw new ApiError(res.status, body.error?.code ?? `HTTP_${res.status}`, body.error?.message ?? res.statusText);
  }
  return body.data as T;
}
