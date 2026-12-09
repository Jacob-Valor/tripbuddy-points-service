import type { components } from "../../lib/api/generated/admin";
import { AUDIENCE, type Tokens } from "../../lib/api/identity-client";

// Staff session: identity's 15-minute points-dashboard token (`expires_in` says how long) and its
// rotating refresh token, renewed a minute before the token ends until identity's 12-hour session
// cap. Kept in sessionStorage: closing the tab signs out. The server checks every token; claims
// read here only drive the screens.
const REFRESH_MARGIN_MS = 60_000;

export type Permission = components["schemas"]["Permission"];

export type Session = {
  accessToken: string;
  expiresAt: number; // epoch ms
  refreshToken: string;
  subject: string;
  appUser: string; // the staff member's own app account (wallet user_id), claim app_sub; "" when the pass has none
  permissions: string[];
};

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

// The session identity's tokens open (a sign-in, a renewal); throws for a token not for this dashboard.
export function sessionFrom(t: Tokens, now: number): Session {
  const c = claimsOf(t.access_token);
  return {
    accessToken: t.access_token,
    expiresAt: now + t.expires_in * 1000,
    refreshToken: t.refresh_token,
    subject: c.sub,
    appUser: c.appSub,
    permissions: c.bp,
  };
}

export function refreshDelay(s: Session, now: number): number {
  return Math.max(0, s.expiresAt - REFRESH_MARGIN_MS - now);
}

export function can(s: Session | null, perm: Permission): boolean {
  return s?.permissions.includes(perm) ?? false;
}

const KEY = "points-dashboard.session";

export function loadSession(): Session | null {
  const raw = sessionStorage.getItem(KEY);
  if (!raw) return null;
  try {
    const s = JSON.parse(raw) as Session;
    return s.expiresAt > Date.now() ? s : null;
  } catch {
    return null;
  }
}

export function saveSession(s: Session | null): void {
  if (s) sessionStorage.setItem(KEY, JSON.stringify(s));
  else sessionStorage.removeItem(KEY);
}
