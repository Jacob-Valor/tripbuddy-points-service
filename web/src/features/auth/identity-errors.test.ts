import { describe, expect, test } from "bun:test";
import { ApiError } from "../../lib/api/errors";
import type { Translate } from "../../lib/i18n";
import en from "../../locales/en.json";
import lo from "../../locales/lo.json";
import { identityError } from "./identity-errors";

const fill = (s: string, vars?: Record<string, string | number>) => s.replace(/\{(\w+)\}/g, (_, v: string) => String(vars?.[v]));
const inEnglish: Translate = (k, vars) => fill(en[k], vars);
const inLao: Translate = (k, vars) => fill(lo[k], vars);

describe("identityError", () => {
  test("a wrong password is our words, not identity's", () => {
    expect(identityError(new ApiError(401, "INVALID_CREDENTIALS", "Invalid email or password"), inEnglish)).toEqual({
      text: "Wrong email or password.",
      restart: false,
    });
  });

  test("a locked account says how many minutes are left, rounded up", () => {
    const e = new ApiError(423, "ACCOUNT_LOCKED", "locked", { seconds_until_unlock: 61 });
    expect(identityError(e, inEnglish).text).toBe("Too many wrong attempts: this account is locked. Try again in 2 min.");
    expect(identityError(e, inLao).text).toContain("2");
  });

  test("identity's rate limit uses its retry_after_seconds", () => {
    const e = new ApiError(429, "RATE_LIMIT_EXCEEDED", "slow down", { retry_after_seconds: 600 });
    expect(identityError(e, inEnglish).text).toBe("Too many attempts. Try again in 10 min.");
  });

  test("identity unreachable through this host is an outage, in both languages", () => {
    const e = new ApiError(502, "IDENTITY_UNAVAILABLE", "sign-in is unavailable");
    expect(identityError(e, inEnglish).text).toBe(en["auth.identityDown"]);
    expect(identityError(e, inLao).text).toBe(lo["auth.identityDown"]);
  });

  test("an expired challenge or a missing authenticator sends the form back to the password", () => {
    expect(identityError(new ApiError(401, "MFA_CHALLENGE_EXPIRED", "expired"), inEnglish).restart).toBe(true);
    expect(identityError(new ApiError(409, "MFA_ENROLMENT_REQUIRED", "enrol"), inEnglish).restart).toBe(true);
    expect(identityError(new ApiError(401, "MFA_INVALID", "bad code"), inEnglish)).toEqual({
      text: "That code is not right. Check your authenticator app and try again.",
      restart: false,
    });
  });

  test("anything else shows identity's message under the generic heading", () => {
    expect(identityError(new ApiError(503, "SERVICE_UNAVAILABLE", "try again"), inEnglish)).toEqual({
      text: "Sign-in failed: try again",
      restart: false,
    });
    expect(identityError(new Error("token is not for points-dashboard"), inEnglish).text).toBe(
      "Sign-in failed: token is not for points-dashboard",
    );
  });
});
