import createClient, { type Middleware } from "openapi-fetch";
import { loadSession } from "../../features/auth/session";
import { toApiError } from "./errors";
import type { paths } from "./generated/admin";

// The staff API is on this origin (ingress path). The token is read from the stored session on
// every request: SessionProvider saves the session before it renders it, so no request can be sent
// before the token is known (no effect ordering between the provider and the router).
const auth: Middleware = {
  onRequest({ request }) {
    const token = loadSession()?.staffToken;
    if (token) request.headers.set("Authorization", `Bearer ${token}`);
    return request;
  },
};

export const points = createClient<paths>({ baseUrl: globalThis.location?.origin ?? "http://localhost" });
points.use(auth);

type Result<T> = { data?: { data?: T }; error?: unknown; response: Response };

// unwrap returns the envelope's data or throws the envelope's error code and message.
export async function unwrap<T>(call: Promise<Result<T>>): Promise<T> {
  const { data, error, response } = await call;
  if (error || !response.ok) throw toApiError(response, error);
  return data?.data as T;
}
