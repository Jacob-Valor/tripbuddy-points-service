import { afterAll, beforeAll, beforeEach, describe, expect, test } from "bun:test";
import { ApiError } from "./errors";
import { identity } from "./identity-client";

type Call = { url: string; init?: RequestInit };
const realFetch = globalThis.fetch;
let calls: Call[] = [];
let reply: Response;

const tokens = { access_token: "a", expires_in: 900, refresh_token: "r", refresh_expires_in: 43200 };

beforeAll(() => {
  globalThis.fetch = (async (url: string | URL, init?: RequestInit) => {
    calls.push({ url: String(url), init });
    return reply;
  }) as typeof fetch;
});
afterAll(() => {
  globalThis.fetch = realFetch;
});
beforeEach(() => {
  calls = [];
  reply = Response.json({ success: true, data: tokens });
});

const sent = () => {
  const c = calls[0] as Call;
  const headers = c.init?.headers as Record<string, string>;
  return { url: c.url, auth: headers.Authorization, body: JSON.parse(String(c.init?.body)) };
};

describe("identity staff routes", () => {
  test("session sends the backend token and the code for the dashboard's audience", async () => {
    expect(await identity.session("backend-1", "123456")).toEqual(tokens);
    expect(sent()).toEqual({
      url: "/api/v1/auth/staff/session",
      auth: "Bearer backend-1",
      body: { audience: "points-dashboard", totp_code: "123456" },
    });
  });

  test("refresh spends the staff refresh token, with the backend token", async () => {
    await identity.refresh("backend-1", "r1");
    expect(sent()).toEqual({
      url: "/api/v1/auth/staff/refresh",
      auth: "Bearer backend-1",
      body: { refresh_token: "r1", audience: "points-dashboard" },
    });
  });

  test("step-up sends the refresh token and a fresh code", async () => {
    await identity.stepUp("backend-1", "r1", "654321");
    expect(sent()).toEqual({
      url: "/api/v1/auth/staff/step-up",
      auth: "Bearer backend-1",
      body: { refresh_token: "r1", audience: "points-dashboard", totp_code: "654321" },
    });
  });

  test("enrolment sends the enrolment code and returns the authenticator once", async () => {
    const enrolment = { otpauth_uri: "otpauth://totp/TripBuddy:s?secret=ABC", recovery_codes: ["a-b", "c-d"] };
    reply = Response.json({ success: true, data: enrolment });
    expect(await identity.enroll("backend-1", "enrol-42")).toEqual(enrolment);
    expect(sent()).toEqual({
      url: "/api/v1/auth/staff/totp/enroll",
      auth: "Bearer backend-1",
      body: { enrollment_code: "enrol-42" },
    });
  });

  test("a TOTP lock surfaces as an ApiError with identity's code and details", async () => {
    reply = Response.json(
      { success: false, error: { code: "ACCOUNT_LOCKED", message: "locked", details: { seconds_until_unlock: 900 } } },
      { status: 423 },
    );
    const e = await identity.session("backend-1", "000000").catch((x) => x);
    expect(e).toBeInstanceOf(ApiError);
    expect([e.status, e.code, e.details]).toEqual([423, "ACCOUNT_LOCKED", { seconds_until_unlock: 900 }]);
  });
});
