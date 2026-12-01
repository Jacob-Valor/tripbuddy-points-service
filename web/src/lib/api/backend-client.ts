import { config } from "../config";
import { readEnvelope } from "./errors";

// tripbuddy-backend auth (existing: /auth/login, /auth/refresh) and the T4 staff-token exchange
// [proposal, backend work]: a backend access token becomes a short-lived EdDSA token for this
// dashboard (`expires_in` says how long). AUDIENCE is what the exchange asks for and what claimsOf
// requires in the token (the staff API's own is internal/auth.StaffAudience).
export const AUDIENCE = "points-dashboard";

export type BackendTokens = { access_token: string; refresh_token: string; expires_in: number };
export type StaffToken = { access_token: string; expires_in: number };

function url(path: string): string {
  return new URL(path, config().backend_url).toString();
}

async function post<T>(path: string, body: unknown, bearer?: string): Promise<T> {
  const headers: Record<string, string> = { "Content-Type": "application/json" };
  if (bearer) headers.Authorization = `Bearer ${bearer}`;
  return readEnvelope<T>(await fetch(url(path), { method: "POST", headers, body: JSON.stringify(body) }));
}

export const backendAuth = {
  login: (email: string, password: string) => post<BackendTokens>("/api/v1/auth/login", { email, password }),
  refresh: (refreshToken: string) => post<BackendTokens>("/api/v1/auth/refresh", { refresh_token: refreshToken }),
  staffToken: (backendAccess: string) => post<StaffToken>("/api/v1/auth/staff-token", { audience: AUDIENCE }, backendAccess),
};
