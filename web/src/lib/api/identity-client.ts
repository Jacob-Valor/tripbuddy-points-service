import { readEnvelope } from "./errors";

// Identity's staff session routes (ID26 stage 1, identity draft 3 §6.1). Each takes the staff
// member's tripbuddy-backend access token as bearer; identity checks it at the backend's
// /auth/me before anything else. The calls go to this origin: cmd/dashboard (vite in dev) forwards
// them to identity's staff-only host, so identity needs no CORS. AUDIENCE is what the passes are
// for and what claimsOf requires (the staff API's own is internal/auth.StaffAudience).
export const AUDIENCE = "points-dashboard";

// A 15-minute staff pass and its single-use refresh token, renewable until the session's 12-hour cap.
export type StaffTokens = { access_token: string; expires_in: number; refresh_token: string; refresh_expires_in: number };
// Shown once: the authenticator to add, and 10 single-use recovery codes.
export type Enrolment = { otpauth_uri: string; recovery_codes: string[] };

async function post<T>(path: string, backendAccess: string, body: unknown): Promise<T> {
  return readEnvelope<T>(
    await fetch(path, {
      method: "POST",
      headers: { "Content-Type": "application/json", Authorization: `Bearer ${backendAccess}` },
      body: JSON.stringify(body),
    }),
  );
}

export const identity = {
  // totpCode is the authenticator code or one recovery code.
  session: (backendAccess: string, totpCode: string) =>
    post<StaffTokens>("/api/v1/auth/staff/session", backendAccess, { audience: AUDIENCE, totp_code: totpCode }),
  refresh: (backendAccess: string, refreshToken: string) =>
    post<StaffTokens>("/api/v1/auth/staff/refresh", backendAccess, { refresh_token: refreshToken, audience: AUDIENCE }),
  // A new pass with a fresh auth_time; the session's 12-hour cap does not move.
  stepUp: (backendAccess: string, refreshToken: string, totpCode: string) =>
    post<StaffTokens>("/api/v1/auth/staff/step-up", backendAccess, {
      refresh_token: refreshToken,
      audience: AUDIENCE,
      totp_code: totpCode,
    }),
  enroll: (backendAccess: string, enrollmentCode: string) =>
    post<Enrolment>("/api/v1/auth/staff/totp/enroll", backendAccess, { enrollment_code: enrollmentCode }),
};
