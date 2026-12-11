import { describe, expect, test } from "bun:test";
import { ApiError } from "../../lib/api/errors";
import { attemptFor, BAN_ERRORS, banError, checkBan, checkUnban, laoLocalToUtc } from "./ban";
import en from "./locales/en.json";
import lo from "./locales/lo.json";

const now = Date.parse("2026-12-09T03:00:00Z"); // 10:00 in Vientiane

describe("laoLocalToUtc", () => {
  test("reads the form's time as Vientiane time (UTC+7)", () => {
    expect(laoLocalToUtc("2027-01-16T00:00")).toBe("2027-01-15T17:00:00.000Z");
  });
  test("anything else is no time", () => {
    for (const v of ["", "2027-01-16", "2027-13-40T99:00", "tomorrow"]) expect(laoLocalToUtc(v)).toBeNull();
  });
});

describe("checkBan", () => {
  const reason = "Abusive messages to a vendor";
  test("a timed ban sends kind, the end in UTC and the trimmed reason", () => {
    expect(checkBan({ kind: "timed", until: "2027-01-16T00:00", reason: `  ${reason} ` }, now)).toEqual({
      body: { kind: "timed", until: "2027-01-15T17:00:00.000Z", reason },
    });
  });
  test("a cheating ban sends until null whatever the form held", () => {
    expect(checkBan({ kind: "cheating", until: "2027-01-16T00:00", reason }, now)).toEqual({
      body: { kind: "cheating", until: null, reason },
    });
  });
  test("a timed ban needs an end in the future, at most 365 days ahead", () => {
    expect(checkBan({ kind: "timed", until: "", reason }, now)).toEqual({ problem: "untilMissing" });
    expect(checkBan({ kind: "timed", until: "2026-12-09T10:00", reason }, now)).toEqual({ problem: "untilPast" });
    expect(checkBan({ kind: "timed", until: "2026-12-09T10:01", reason }, now)).toHaveProperty("body");
    expect(checkBan({ kind: "timed", until: "2027-12-09T10:00", reason }, now)).toHaveProperty("body"); // exactly 365 days
    expect(checkBan({ kind: "timed", until: "2027-12-09T10:01", reason }, now)).toEqual({ problem: "untilTooFar" });
  });
  test("the reason needs 5 characters once trimmed", () => {
    expect(checkBan({ kind: "cheating", until: "", reason: "  abcd   " }, now)).toEqual({ problem: "reasonShort" });
    expect(checkBan({ kind: "cheating", until: "", reason: "abcde" }, now)).toHaveProperty("body");
  });
  test("unban: the trimmed reason, or null when too short", () => {
    expect(checkUnban("  Appeal accepted ")).toBe("Appeal accepted");
    expect(checkUnban(" ok  ")).toBeNull();
  });
});

describe("attemptFor (Idempotency-Key)", () => {
  let n = 0;
  const key = () => `k${++n}`;
  test("a retry of the same body keeps its key; a changed body gets a new one", () => {
    const first = attemptFor(null, { reason: "Appeal accepted" }, key);
    expect(attemptFor(first, { reason: "Appeal accepted" }, key)).toBe(first);
    const other = attemptFor(first, { reason: "Appeal accepted twice" }, key);
    expect(other.key).not.toBe(first.key);
  });
  test("the default key is a UUID", () => {
    expect(attemptFor(null, {}).key).toMatch(/^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/);
  });
});

describe("banError", () => {
  const refusal = (status: number, code: string) => new ApiError(status, code, "server words");
  test("every backend ban error code has its own text in English and Lao", () => {
    const codes = [
      "AUTHENTICATION_ERROR",
      "ACCOUNT_BANNED",
      "IDEMPOTENCY_KEY_REUSED",
      "FORBIDDEN",
      "STEP_UP_REQUIRED",
      "CANNOT_BAN_STAFF",
      "USER_NOT_FOUND",
      "ALREADY_BANNED",
      "NOT_BANNED",
      "VALIDATION_ERROR",
      "RATE_LIMIT_EXCEEDED",
      "BAN_REQUIRES_SUPER_ADMIN",
    ];
    expect(Object.keys(BAN_ERRORS).sort()).toEqual(codes.sort());
    for (const code of codes) {
      const { key } = banError(
        refusal(["ALREADY_BANNED", "NOT_BANNED", "IDEMPOTENCY_KEY_REUSED"].includes(code) ? 409 : 403, code),
      );
      expect(key).toBe(`ban.error.${code}` as typeof key);
      expect((en as Record<string, string>)[key as string]).toBeTruthy();
      expect((lo as Record<string, string>)[key as string]).toBeTruthy();
    }
  });
  test("step-up and an expired backend sign-in offer signing in again; others do not", () => {
    expect(banError(refusal(403, "STEP_UP_REQUIRED")).signIn).toBe(true);
    expect(banError(refusal(401, "AUTHENTICATION_ERROR")).signIn).toBe(true);
    expect(banError(refusal(409, "ALREADY_BANNED")).signIn).toBe(false);
    expect(banError(refusal(403, "FORBIDDEN")).signIn).toBe(false);
  });
  test("a staff ban only a super-admin may change is our own text, with no sign-in offer", () => {
    expect(banError(refusal(403, "BAN_REQUIRES_SUPER_ADMIN"))).toEqual({
      key: "ban.error.BAN_REQUIRES_SUPER_ADMIN",
      signIn: false,
      detail: null,
    });
  });
  test("step-up offers a new sign-in, the only thing that renews the backend token's auth_time", () => {
    expect(banError(refusal(403, "STEP_UP_REQUIRED"))).toEqual({ key: "ban.error.STEP_UP_REQUIRED", signIn: true, detail: null });
    expect(en["ban.error.STEP_UP_REQUIRED"]).toContain("Sign in again");
  });
  test("our words replace the server's, except a validation detail and an unknown code", () => {
    expect(banError(refusal(409, "ALREADY_BANNED")).detail).toBeNull();
    expect(banError(refusal(422, "VALIDATION_ERROR")).detail).toBe("VALIDATION_ERROR: server words");
    expect(banError(refusal(400, "SOMETHING_NEW"))).toEqual({ key: null, signIn: false, detail: "SOMETHING_NEW: server words" });
  });
  test("a 5xx, no answer or a client failure is an outage, safe to retry", () => {
    for (const e of [new ApiError(503, "SERVICE_UNAVAILABLE", "x"), new TypeError("Failed to fetch"), "boom"])
      expect(banError(e)).toEqual({ key: "ban.error.outage", signIn: false, detail: null });
  });
});
