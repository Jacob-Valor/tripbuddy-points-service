import { describe, expect, test } from "bun:test";
import { ApiError } from "../../lib/api/errors";
import main from "../../locales/en.json";
import mainLo from "../../locales/lo.json";
import type { AuthTranslate } from "./i18n";
import authEn from "./locales/en.json";
import authLo from "./locales/lo.json";
import { signInError } from "./signin-errors";

const fill = (s: string, vars?: Record<string, string | number>) => s.replace(/\{(\w+)\}/g, (_, v: string) => String(vars?.[v]));
const en = { ...main, ...authEn };
const lo = { ...mainLo, ...authLo };
const inEnglish: AuthTranslate = (k, vars) => fill(en[k], vars);
const inLao: AuthTranslate = (k, vars) => fill(lo[k], vars);

describe("signInError", () => {
  test("a wrong password at the backend is our words, not the backend's", () => {
    expect(signInError(new ApiError(401, "INVALID_CREDENTIALS", "Invalid email or password"), inEnglish)).toEqual({
      text: "Wrong email or password.",
    });
  });

  test("a locked backend account says how many minutes are left, rounded up", () => {
    const e = new ApiError(423, "ACCOUNT_LOCKED", "locked", { seconds_until_unlock: 61 });
    expect(signInError(e, inEnglish).text).toBe("Too many wrong attempts: this account is locked. Try again in 2 min.");
    expect(signInError(e, inLao).text).toContain("2");
  });

  test("identity's TOTP lock without a wait says the 15-minute lock", () => {
    expect(signInError(new ApiError(423, "ACCOUNT_LOCKED", "locked"), inEnglish).text).toBe(
      "Five wrong codes: sign-in is locked for 15 minutes. Try again later.",
    );
  });

  test("a rate limit uses retry_after_seconds, or says to wait when it has none", () => {
    expect(signInError(new ApiError(429, "RATE_LIMIT_EXCEEDED", "", { retry_after_seconds: 600 }), inEnglish).text).toBe(
      "Too many attempts. Try again in 10 min.",
    );
    expect(signInError(new ApiError(429, "RATE_LIMIT_EXCEEDED", ""), inEnglish).text).toBe(en["auth.tooManyUntimed"]);
  });

  test("identity or its backend check unreachable is an outage, in both languages", () => {
    for (const code of ["IDENTITY_UNAVAILABLE", "STATUS_UNAVAILABLE"]) {
      expect(signInError(new ApiError(503, code, ""), inEnglish)).toEqual({ text: en["auth.identityDown"] });
      expect(signInError(new ApiError(503, code, ""), inLao).text).toBe(lo["auth.identityDown"]);
    }
  });

  test("a backend token identity refused, a disabled account or no access go back to the password", () => {
    expect(signInError(new ApiError(401, "AUTHENTICATION_ERROR", ""), inEnglish)).toEqual({
      text: "Your sign-in has ended. Enter your email and password again.",
      back: "password",
    });
    expect(signInError(new ApiError(403, "ACCOUNT_DISABLED", ""), inEnglish)).toEqual({
      text: en["auth.inactive"],
      back: "password",
    });
    expect(signInError(new ApiError(403, "AUTHORIZATION_ERROR", ""), inEnglish)).toEqual({
      text: en["auth.noAccess"],
      back: "password",
    });
  });

  test("no authenticator yet opens the enrolment step; a wrong code stays", () => {
    expect(signInError(new ApiError(403, "MFA_ENROLMENT_REQUIRED", ""), inEnglish).back).toBe("enrol");
    expect(signInError(new ApiError(401, "MFA_INVALID", "bad code"), inEnglish)).toEqual({
      text: "That code is not right. Check your authenticator app and try again.",
    });
  });

  test("the design's not-enrolled answer (403, details.reason mfa_required) opens the enrolment step, whatever the code", () => {
    for (const code of ["AUTHORIZATION_ERROR", "MFA_REQUIRED"]) {
      expect(signInError(new ApiError(403, code, "", { reason: "mfa_required" }), inEnglish)).toEqual({
        text: "Your authenticator is not set up yet. Enter the enrolment code your team lead gave you.",
        back: "enrol",
      });
    }
    expect(signInError(new ApiError(401, "MFA_INVALID", "", { reason: "mfa_required" }), inEnglish).back).toBeUndefined();
  });

  test("anything else shows the server's message under the generic heading", () => {
    expect(signInError(new ApiError(503, "SERVICE_UNAVAILABLE", "try again"), inEnglish)).toEqual({
      text: "Sign-in failed: try again",
    });
    expect(signInError(new Error("token is not for points-dashboard"), inEnglish).text).toBe(
      "Sign-in failed: token is not for points-dashboard",
    );
  });
});
