import { z } from "zod";
import type { BanBody } from "../../lib/api/backend-ban";
import { ApiError } from "../../lib/api/errors";
import { DAY_MS } from "../../lib/dates";

// The backend's rules for a ban (contracts/http/backend-ban.proposal.md): a reason of at least 5
// characters once trimmed, and a timed ban ending in the future, at most [365 days] ahead. The
// backend still decides; these only stop a form the backend would refuse anyway.
export const BAN_MIN_REASON = 5;
export const BAN_MAX_DAYS = 365;

// The form's `until` is a datetime-local value read as Vientiane time (UTC+7, no DST), the time
// every other screen shows; the backend gets UTC ISO-8601.
export function laoLocalToUtc(local: string): string | null {
  if (!/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}$/.test(local)) return null;
  const ms = Date.parse(`${local}:00+07:00`);
  return Number.isNaN(ms) ? null : new Date(ms).toISOString();
}

export type BanInput = { kind: "cheating" | "timed"; until: string; reason: string };
export type BanProblem = "untilMissing" | "untilPast" | "untilTooFar" | "reasonShort";

const reason = z.string().trim().min(BAN_MIN_REASON);

// The body to send, or the first problem with the form (in the order the fields are shown).
export function checkBan(input: BanInput, now: number): { body: BanBody } | { problem: BanProblem } {
  let body: BanBody;
  if (input.kind === "timed") {
    const until = laoLocalToUtc(input.until);
    if (!until) return { problem: "untilMissing" };
    const at = Date.parse(until);
    if (at <= now) return { problem: "untilPast" };
    if (at > now + BAN_MAX_DAYS * DAY_MS) return { problem: "untilTooFar" };
    body = { kind: "timed", until, reason: input.reason.trim() };
  } else {
    body = { kind: "cheating", until: null, reason: input.reason.trim() };
  }
  if (!reason.safeParse(input.reason).success) return { problem: "reasonShort" };
  return { body };
}

export function checkUnban(input: string): string | null {
  return reason.safeParse(input).success ? input.trim() : null;
}

// One Idempotency-Key per submit: a retry of the same body (after an outage or a step-up) reuses
// it, so the backend answers the first result instead of acting twice; a changed body gets a new one.
export type Attempt = { key: string; body: string };

export function attemptFor(prev: Attempt | null, body: unknown, newKey: () => string = () => crypto.randomUUID()): Attempt {
  const json = JSON.stringify(body);
  return prev && prev.body === json ? prev : { key: newKey(), body: json };
}

// Every error code the backend's ban routes answer, in this screen's words (clients branch on
// error.code). STEP_UP_REQUIRED: the backend reads auth_time from its own access token, which only
// a new backend sign-in renews, so the dashboard's authenticator-code prompt cannot clear it.
// BAN_REQUIRES_SUPER_ADMIN is the older admin routes' refusal to change a staff ban.
export const BAN_ERRORS = {
  AUTHENTICATION_ERROR: "ban.error.AUTHENTICATION_ERROR",
  ACCOUNT_BANNED: "ban.error.ACCOUNT_BANNED",
  IDEMPOTENCY_KEY_REUSED: "ban.error.IDEMPOTENCY_KEY_REUSED",
  FORBIDDEN: "ban.error.FORBIDDEN",
  STEP_UP_REQUIRED: "ban.error.STEP_UP_REQUIRED",
  CANNOT_BAN_STAFF: "ban.error.CANNOT_BAN_STAFF",
  USER_NOT_FOUND: "ban.error.USER_NOT_FOUND",
  ALREADY_BANNED: "ban.error.ALREADY_BANNED",
  NOT_BANNED: "ban.error.NOT_BANNED",
  VALIDATION_ERROR: "ban.error.VALIDATION_ERROR",
  RATE_LIMIT_EXCEEDED: "ban.error.RATE_LIMIT_EXCEEDED",
  BAN_REQUIRES_SUPER_ADMIN: "ban.error.BAN_REQUIRES_SUPER_ADMIN",
} as const;

export type BanErrorKey = (typeof BAN_ERRORS)[keyof typeof BAN_ERRORS] | "ban.error.outage";

// What a failed backend call means: a known code's text key, `signIn` when signing in again clears
// it (an old sign-in or an expired backend token), and `detail` (the server's words) for a code we
// have no text for. Anything that is not a 4xx answer is an outage: safe to retry with the same key.
export function banError(e: unknown): { key: BanErrorKey | null; signIn: boolean; detail: string | null } {
  if (!(e instanceof ApiError) || e.status < 400 || e.status >= 500)
    return { key: "ban.error.outage", signIn: false, detail: null };
  const key = (BAN_ERRORS as Record<string, BanErrorKey>)[e.code] ?? null;
  return {
    key,
    signIn: e.code === "STEP_UP_REQUIRED" || e.code === "AUTHENTICATION_ERROR",
    detail: key === null || e.code === "VALIDATION_ERROR" ? `${e.code}: ${e.message}` : null,
  };
}
