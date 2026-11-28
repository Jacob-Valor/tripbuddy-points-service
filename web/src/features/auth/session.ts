import { AUDIENCE } from "../../lib/api/backend-client";
import type { components } from "../../lib/api/generated/admin";

// Staff session: a short-lived points-dashboard token from tripbuddy-backend (T4; its `expires_in`
// says how long), renewed a minute before it ends with the backend access token (refreshed through
// /auth/refresh when needed). Kept in sessionStorage: closing the tab signs out. The server checks
// every token; claims read here only drive the screens.
const REFRESH_MARGIN_MS = 60_000;

export type Permission = components["schemas"]["Permission"];

export type Session = {
  staffToken: string;
  staffExpiresAt: number; // epoch ms
  backendAccess: string;
  backendRefresh: string;
  subject: string;
  permissions: string[];
};

export type Claims = { sub: string; bp: string[] };

export function claimsOf(token: string): Claims {
  const part = token.split(".")[1];
  if (!part) throw new Error("not a JWT");
  const raw = JSON.parse(atob(part.replace(/-/g, "+").replace(/_/g, "/"))) as Record<string, unknown>;
  const aud = typeof raw.aud === "string" ? [raw.aud] : Array.isArray(raw.aud) ? (raw.aud as string[]) : [];
  if (!aud.includes(AUDIENCE)) throw new Error(`token is not for ${AUDIENCE}`);
  return { sub: String(raw.sub ?? ""), bp: Array.isArray(raw.bp) ? (raw.bp as string[]) : [] };
}

export function refreshDelay(s: Session, now: number): number {
  return Math.max(0, s.staffExpiresAt - REFRESH_MARGIN_MS - now);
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
    return s.staffExpiresAt > Date.now() ? s : null;
  } catch {
    return null;
  }
}

export function saveSession(s: Session | null): void {
  if (s) sessionStorage.setItem(KEY, JSON.stringify(s));
  else sessionStorage.removeItem(KEY);
}
