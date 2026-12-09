import { type BackendTokens, backendAuth } from "../../lib/api/backend-client";
import { ApiError } from "../../lib/api/errors";
import { AUDIENCE, identity, type StaffTokens } from "../../lib/api/identity-client";
import type { Session } from "./session";

// What makes a session: a staff pass turned into a Session (sign-in), and its renewal or step-up.

export type BackendLogin = Pick<BackendTokens, "access_token" | "refresh_token">;
export type Claims = { sub: string; appSub: string; bp: string[] };

export function claimsOf(token: string): Claims {
  const part = token.split(".")[1];
  if (!part) throw new Error("not a JWT");
  const raw = JSON.parse(atob(part.replace(/-/g, "+").replace(/_/g, "/"))) as Record<string, unknown>;
  const aud = typeof raw.aud === "string" ? [raw.aud] : Array.isArray(raw.aud) ? (raw.aud as string[]) : [];
  if (!aud.includes(AUDIENCE)) throw new Error(`token is not for ${AUDIENCE}`);
  return {
    sub: String(raw.sub ?? ""),
    appSub: typeof raw.app_sub === "string" ? raw.app_sub : "",
    bp: Array.isArray(raw.bp) ? (raw.bp as string[]) : [],
  };
}

// The session a staff pass opens; throws for a pass not for this dashboard.
export function sessionFrom(t: StaffTokens, backend: BackendLogin, now: number): Session {
  const c = claimsOf(t.access_token);
  return {
    accessToken: t.access_token,
    expiresAt: now + t.expires_in * 1000,
    refreshToken: t.refresh_token,
    backendAccess: backend.access_token,
    backendRefresh: backend.refresh_token,
    subject: c.sub,
    appUser: c.appSub,
    permissions: c.bp,
  };
}

// Spends the session's staff refresh token at identity: a renewal, or a step-up with totpCode.
// Identity checks the backend token first and answers AUTHENTICATION_ERROR when the backend refused
// it (it lasts 120 minutes); nothing was spent then, so the backend token is refreshed once and the
// call repeated. The backend refresh spent the old backend pair, so the new one goes to keep before
// the repeat: a refused repeat (a wrong step-up code) must not leave the session on a dead pair.
export async function renew(s: Session, totpCode: string | undefined, keep: (s: Session) => void): Promise<Session> {
  const call = (backendAccess: string) =>
    totpCode === undefined
      ? identity.refresh(backendAccess, s.refreshToken)
      : identity.stepUp(backendAccess, s.refreshToken, totpCode);
  const backend: BackendLogin = { access_token: s.backendAccess, refresh_token: s.backendRefresh };
  try {
    return sessionFrom(await call(backend.access_token), backend, Date.now());
  } catch (e) {
    if (!(e instanceof ApiError) || e.code !== "AUTHENTICATION_ERROR") throw e;
    const renewed = await backendAuth.refresh(s.backendRefresh);
    keep({ ...s, backendAccess: renewed.access_token, backendRefresh: renewed.refresh_token });
    return sessionFrom(await call(renewed.access_token), renewed, Date.now());
  }
}
