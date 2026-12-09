import type { components } from "../../lib/api/generated/admin";

// Staff session (ID26): the tripbuddy-backend sign-in, which identity checks on every staff call,
// and identity's 15-minute staff pass (`expires_in` says how long) with its single-use refresh
// token, renewed a minute before the pass ends until identity's 12-hour session cap (staff-pass.ts
// makes and renews it). Kept in sessionStorage: closing the tab signs out. The server checks every
// token; claims read here only drive the screens.
const REFRESH_MARGIN_MS = 60_000;

export type Permission = components["schemas"]["Permission"];

export type Session = {
  accessToken: string; // identity's staff pass, the staff API's bearer
  expiresAt: number; // epoch ms
  refreshToken: string; // identity's staff refresh token
  backendAccess: string;
  backendRefresh: string;
  subject: string; // the backend user id, which is also the staff member's wallet user_id
  appUser: string; // claim app_sub when a pass carries one, else ""
  permissions: string[];
};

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
