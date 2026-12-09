import { config } from "../config";
import { readEnvelope } from "./errors";

// tripbuddy-backend sign-in, unchanged for staff (ID26, identity draft 3 §6.4, draft 3:375): the backend access
// token it returns is what identity's staff routes check (identity-client.ts).
export type BackendTokens = { access_token: string; refresh_token: string; expires_in: number };

async function post<T>(path: string, body: unknown): Promise<T> {
  return readEnvelope<T>(
    await fetch(new URL(path, config().backend_url), {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    }),
  );
}

export const backendAuth = {
  login: (email: string, password: string) => post<BackendTokens>("/api/v1/auth/login", { email, password }),
  refresh: (refreshToken: string) => post<BackendTokens>("/api/v1/auth/refresh", { refresh_token: refreshToken }),
};
