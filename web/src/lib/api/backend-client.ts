import { config } from "../config";
import { readEnvelope } from "./errors";

// tripbuddy-backend sign-in, unchanged for staff (ID26, identity draft 3 §6.4, draft 3:375): the backend access
// token it returns is what identity's staff routes check (identity-client.ts).
export type BackendTokens = { access_token: string; refresh_token: string; expires_in: number };

// One backend call: JSON body (none for GET), optional bearer and extra headers; a refusal or a
// body that is not the envelope becomes an ApiError (readEnvelope), so screens branch on error.code.
export async function backendCall<T>(
  method: "GET" | "POST",
  path: string,
  { body, bearer, headers: extra }: { body?: unknown; bearer?: string; headers?: Record<string, string> } = {},
): Promise<T> {
  const headers: Record<string, string> = { ...extra };
  if (body !== undefined) headers["Content-Type"] = "application/json";
  if (bearer) headers.Authorization = `Bearer ${bearer}`;
  return readEnvelope<T>(
    await fetch(new URL(path, config().backend_url), {
      method,
      headers,
      body: body === undefined ? undefined : JSON.stringify(body),
    }),
  );
}

const post = <T>(path: string, body: unknown) => backendCall<T>("POST", path, { body });

export const backendAuth = {
  login: (email: string, password: string) => post<BackendTokens>("/api/v1/auth/login", { email, password }),
  refresh: (refreshToken: string) => post<BackendTokens>("/api/v1/auth/refresh", { refresh_token: refreshToken }),
};
