import createClient, { type Middleware } from "openapi-fetch";
import { ApiError } from "./errors";
import type { paths } from "./generated/admin";

// The staff API is on this origin (ingress path); the token comes from the live session.
let currentToken: () => string | null = () => null;

export function setTokenSource(source: () => string | null): void {
  currentToken = source;
}

const auth: Middleware = {
  onRequest({ request }) {
    const token = currentToken();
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
  if (error || !response.ok) {
    const e = (error ?? {}) as { error?: { code?: string; message?: string } };
    throw new ApiError(response.status, e.error?.code ?? `HTTP_${response.status}`, e.error?.message ?? response.statusText);
  }
  return data?.data as T;
}
