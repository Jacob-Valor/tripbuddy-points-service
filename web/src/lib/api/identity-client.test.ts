import { afterAll, beforeAll, beforeEach, describe, expect, test } from "bun:test";
import { ApiError } from "./errors";
import { identity } from "./identity-client";

type Call = { url: string; init?: RequestInit };
const realFetch = globalThis.fetch;
let calls: Call[] = [];
let reply: Response;

const tokens = { access_token: "a", refresh_token: "r", token_type: "Bearer", expires_in: 900, refresh_expires_in: 43200 };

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
  return { url: c.url, headers: c.init?.headers as Record<string, string>, body: JSON.parse(String(c.init?.body)) };
};

describe("identity", () => {
  test("login sends the dashboard's staff client and returns the authenticator challenge", async () => {
    reply = Response.json({ success: true, data: { mfa_required: true, challenge_id: "ch1", enrolled: true, expires_in: 300 } });
    expect(await identity.login("s@tripbuddy.la", "pw")).toEqual({ challenge_id: "ch1", enrolled: true, expires_in: 300 });
    const s = sent();
    expect(s.url).toBe("/api/v1/auth/login");
    expect(s.body).toEqual({ email: "s@tripbuddy.la", password: "pw", client_id: "points-dashboard-web" });
    expect(s.headers.Authorization).toBeUndefined();
  });

  test("a login answered with tokens instead of a challenge is refused (not a staff client)", async () => {
    await expect(identity.login("s@tripbuddy.la", "pw")).rejects.toThrow("authenticator code");
  });

  test("the authenticator step sends the challenge with a code or a recovery code", async () => {
    expect(await identity.verify("ch1", { code: "123456" })).toEqual(tokens);
    expect(sent()).toMatchObject({ url: "/api/v1/auth/mfa/totp/challenge", body: { challenge_id: "ch1", code: "123456" } });
    calls = [];
    await identity.verify("ch1", { recovery_code: "abcd-efgh-ijkl" });
    expect(sent().body).toEqual({ challenge_id: "ch1", recovery_code: "abcd-efgh-ijkl" });
  });

  test("step-up sends only the code, with the session's token as bearer", async () => {
    await identity.stepUp("access-1", "654321");
    const s = sent();
    expect([s.url, s.headers.Authorization]).toEqual(["/api/v1/auth/mfa/totp/challenge", "Bearer access-1"]);
    expect(s.body).toEqual({ code: "654321" });
  });

  test("refresh sends the refresh token; logout ends the bearer's session", async () => {
    await identity.refresh("r1");
    expect(sent()).toMatchObject({ url: "/api/v1/auth/refresh", body: { refresh_token: "r1" } });
    calls = [];
    await identity.logout("access-1");
    expect(sent()).toMatchObject({ url: "/api/v1/auth/logout", body: {}, headers: { Authorization: "Bearer access-1" } });
  });

  test("a locked account surfaces as an ApiError with identity's code and details", async () => {
    reply = Response.json(
      {
        success: false,
        error: { code: "ACCOUNT_LOCKED", message: "locked", status_code: 423, details: { seconds_until_unlock: 90 } },
      },
      { status: 423 },
    );
    const e = await identity.login("s@tripbuddy.la", "bad").catch((x) => x);
    expect(e).toBeInstanceOf(ApiError);
    expect([e.status, e.code, e.details]).toEqual([423, "ACCOUNT_LOCKED", { seconds_until_unlock: 90 }]);
  });
});
