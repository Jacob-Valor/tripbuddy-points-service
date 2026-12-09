import { ApiError } from "../../lib/api/errors";
import type { I18nKey } from "../../lib/i18n";
import type { AuthKey, AuthTranslate } from "./i18n";

// What each sign-in refusal tells staff, by error.code. From the backend login
// (tripbuddy-backend app/modules/auth): INVALID_CREDENTIALS, ACCOUNT_LOCKED, ACCOUNT_BANNED,
// RATE_LIMIT_EXCEEDED. From identity's staff routes, named by identity draft 3: the backend's
// /auth/me refused the token (AUTHENTICATION_ERROR, ACCOUNT_DISABLED) or did not answer
// (STATUS_UNAVAILABLE) (draft 3:291); a not-enrolled account answers 403 with details.reason
// mfa_required (draft 3:267, new details go in details.reason, draft 3:156). The rest is a
// [proposal] for tripbuddy-auth#1, from identity's existing code: a wrong code (MFA_INVALID); five
// wrong codes lock for 15 minutes (ACCOUNT_LOCKED, the backend's stable code, draft 3:155); not an
// ADMIN_ account or no grant (AUTHORIZATION_ERROR); no authenticator yet (MFA_ENROLMENT_REQUIRED);
// a bad enrolment code (MFA_ENROLMENT_CODE_INVALID). IDENTITY_UNAVAILABLE comes from this host's
// forwarder. back: the step the form moves to. untimed: the text when the answer carries no wait.
type Refusal = { key: AuthKey | I18nKey; back?: "password" | "enrol"; untimed?: AuthKey };

const refusals: Partial<Record<string, Refusal>> = {
  INVALID_CREDENTIALS: { key: "auth.badLogin" },
  ACCOUNT_LOCKED: { key: "auth.locked", untimed: "auth.lockedCodes" },
  ACCOUNT_BANNED: { key: "auth.inactive" },
  RATE_LIMIT_EXCEEDED: { key: "auth.tooMany", untimed: "auth.tooManyUntimed" },
  AUTHENTICATION_ERROR: { key: "auth.signInAgain", back: "password" },
  ACCOUNT_DISABLED: { key: "auth.inactive", back: "password" },
  AUTHORIZATION_ERROR: { key: "auth.noAccess", back: "password" },
  STATUS_UNAVAILABLE: { key: "auth.identityDown" },
  IDENTITY_UNAVAILABLE: { key: "auth.identityDown" },
  MFA_INVALID: { key: "auth.codeWrong" },
  MFA_ENROLMENT_REQUIRED: { key: "auth.notEnrolled", back: "enrol" },
  MFA_ENROLMENT_CODE_INVALID: { key: "auth.enrolCodeInvalid" },
};

export type SignInError = { text: string; back?: "password" | "enrol" };

export function signInError(e: unknown, t: AuthTranslate): SignInError {
  const notEnrolled = e instanceof ApiError && e.status === 403 && e.details.reason === "mfa_required";
  const r = e instanceof ApiError ? refusals[notEnrolled ? "MFA_ENROLMENT_REQUIRED" : e.code] : undefined;
  if (!r || !(e instanceof ApiError)) return { text: t("auth.failed", { message: e instanceof Error ? e.message : String(e) }) };
  const wait = e.details.seconds_until_unlock ?? e.details.retry_after_seconds;
  const text =
    wait === undefined && r.untimed ? t(r.untimed) : t(r.key, { minutes: Math.max(1, Math.ceil(Number(wait ?? 0) / 60)) });
  return r.back ? { text, back: r.back } : { text };
}
