// Staff session: a 15-minute points-dashboard token from tripbuddy-backend (T4), renewed a minute
// before it ends with the backend access token (refreshed through /auth/refresh when needed).
// Kept in sessionStorage: closing the tab signs out. The server checks every token; claims read
// here only drive the screens.
export const AUDIENCE = "points-dashboard";
export const REFRESH_MARGIN_MS = 60_000;

export type Permission = "bp.read" | "bp.adjust" | "bp.approve" | "bp.kill_switch" | "bp.report";

export type Session = {
  staffToken: string;
  staffExpiresAt: number; // epoch ms
  backendAccess: string;
  backendRefresh: string;
  subject: string;
  permissions: string[];
};

export type Claims = { sub: string; bp: string[]; aud: string[]; exp: number };

export function claimsOf(token: string): Claims {
  const part = token.split(".")[1];
  if (!part) throw new Error("not a JWT");
  const raw = JSON.parse(atob(part.replace(/-/g, "+").replace(/_/g, "/"))) as Record<string, unknown>;
  const aud = typeof raw.aud === "string" ? [raw.aud] : Array.isArray(raw.aud) ? (raw.aud as string[]) : [];
  if (!aud.includes(AUDIENCE)) throw new Error(`token is not for ${AUDIENCE}`);
  return {
    sub: String(raw.sub ?? ""),
    bp: Array.isArray(raw.bp) ? (raw.bp as string[]) : [],
    aud,
    exp: Number(raw.exp ?? 0),
  };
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
