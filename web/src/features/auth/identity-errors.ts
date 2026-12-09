import { ApiError } from "../../lib/api/errors";
import type { I18nKey, Translate } from "../../lib/i18n";

// What each identity refusal tells staff, by error.code (tripbuddy-auth internal/auth/session.go,
// mfa.go, internal/ratelimit; IDENTITY_UNAVAILABLE comes from this host's forwarder). restart: the
// challenge is gone (expired, five wrong codes, or the account has no authenticator), so the
// sign-in starts again from the password.
const refusals: Partial<Record<string, { key: I18nKey; restart?: true }>> = {
  INVALID_CREDENTIALS: { key: "auth.badLogin" },
  ACCOUNT_LOCKED: { key: "auth.locked" },
  AUTH_ACCOUNT_INACTIVE: { key: "auth.inactive" },
  AUTH_CLIENT_INVALID: { key: "auth.clientInvalid" },
  RATE_LIMIT_EXCEEDED: { key: "auth.tooMany" },
  IDENTITY_UNAVAILABLE: { key: "auth.identityDown" },
  MFA_INVALID: { key: "auth.codeWrong" },
  MFA_CHALLENGE_EXPIRED: { key: "auth.challengeExpired", restart: true },
  MFA_ENROLMENT_REQUIRED: { key: "auth.notEnrolled", restart: true },
};

export function identityError(e: unknown, t: Translate): { text: string; restart: boolean } {
  const r = e instanceof ApiError ? refusals[e.code] : undefined;
  if (r && e instanceof ApiError) {
    const wait = Number(e.details.seconds_until_unlock ?? e.details.retry_after_seconds ?? 0);
    return { text: t(r.key, { minutes: Math.max(1, Math.ceil(wait / 60)) }), restart: r.restart ?? false };
  }
  return { text: t("auth.failed", { message: e instanceof Error ? e.message : String(e) }), restart: false };
}
