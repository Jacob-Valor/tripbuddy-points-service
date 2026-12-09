import createClient, { type Middleware } from "openapi-fetch";
import { reauthenticate } from "../../features/auth/reauth";
import { loadSession } from "../../features/auth/session";
import { type Envelope, isReauthCode, toApiError } from "./errors";
import type { paths } from "./generated/admin";

const retryable = new WeakMap<Request, Request>();

const bearer = (request: Request) => {
  const token = loadSession()?.accessToken;
  if (token) request.headers.set("Authorization", `Bearer ${token}`);
};

// The token is read from the stored session on every request: SessionProvider saves the session
// before it renders it, so no request can be sent before the token is known (no effect ordering
// between the provider and the router). A refusal staff clear with their authenticator code
// (STEP_UP_REQUIRED, MFA_REQUIRED) asks for it and sends the same request once more with the
// renewed token; the guard refused it before doing anything, so the retry is the first attempt.
export const staffAuth: Middleware = {
  onRequest({ request }) {
    bearer(request);
    // fetch spends a body; keep a copy for that one retry.
    if (request.body) retryable.set(request, request.clone());
    return request;
  },
  async onResponse({ request, response, options }) {
    if (response.status !== 403) return response;
    const body: Envelope | null = await response
      .clone()
      .json()
      .catch(() => null);
    if (!isReauthCode(body?.error?.code) || !(await reauthenticate())) return response;
    const again = retryable.get(request) ?? request;
    bearer(again);
    // Called detached: window.fetch refuses to run with options as `this` (Illegal invocation).
    const { fetch } = options;
    return fetch(again);
  },
};

// The staff API is on this origin (ingress path).
export const points = createClient<paths>({ baseUrl: globalThis.location?.origin ?? "http://localhost" });
points.use(staffAuth);

type Result<T> = { data?: { data?: T }; error?: unknown; response: Response };

export async function unwrap<T>(call: Promise<Result<T>>): Promise<T> {
  const { data, error, response } = await call;
  if (error || !response.ok) throw toApiError(response, error);
  return data?.data as T;
}
