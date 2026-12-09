import { readEnvelope } from "./errors";

// tripbuddy-identity's staff sign-in (tripbuddy-auth internal/auth/session.go and mfa.go). The calls
// go to this origin: cmd/dashboard (vite in dev) forwards these paths to IDENTITY_URL, so identity
// needs no CORS (identity draft 3 §6.1). CLIENT_ID makes identity look the account up in the staff
// realm and sign tokens for AUDIENCE, which claimsOf requires (the staff API's own is
// internal/auth.StaffAudience).
export const AUDIENCE = "points-dashboard";
export const CLIENT_ID = "points-dashboard-web";

// A staff password never signs in alone: identity answers with a 5-minute challenge for the
// authenticator step. `enrolled` is false until the staff member has set up an authenticator.
export type Challenge = { challenge_id: string; enrolled: boolean; expires_in: number };
export type Tokens = { access_token: string; refresh_token: string; expires_in: number; refresh_expires_in: number };
export type Proof = { code: string } | { recovery_code: string };

async function post<T>(path: string, body: unknown, bearer?: string): Promise<T> {
  const headers: Record<string, string> = { "Content-Type": "application/json" };
  if (bearer) headers.Authorization = `Bearer ${bearer}`;
  return readEnvelope<T>(await fetch(path, { method: "POST", headers, body: JSON.stringify(body) }));
}

export const identity = {
  login: async (email: string, password: string): Promise<Challenge> => {
    const c = await post<Challenge & { mfa_required?: boolean }>("/api/v1/auth/login", { email, password, client_id: CLIENT_ID });
    if (c.mfa_required !== true)
      throw new Error("identity did not ask for the authenticator code: is points-dashboard-web a staff client?");
    return { challenge_id: c.challenge_id, enrolled: c.enrolled, expires_in: c.expires_in };
  },
  verify: (challengeId: string, proof: Proof) =>
    post<Tokens>("/api/v1/auth/mfa/totp/challenge", { challenge_id: challengeId, ...proof }),
  // The same route with the session's token is the step-up: identity stamps a fresh authenticator
  // time (and totp) on the session; the next refresh carries it into the token.
  stepUp: (accessToken: string, code: string) => post<unknown>("/api/v1/auth/mfa/totp/challenge", { code }, accessToken),
  // Rotating: the old refresh token is spent, and spending it twice ends the session.
  refresh: (refreshToken: string) => post<Tokens>("/api/v1/auth/refresh", { refresh_token: refreshToken }),
  // Ends this session (the token's sid) only.
  logout: (accessToken: string) => post<unknown>("/api/v1/auth/logout", {}, accessToken),
};
