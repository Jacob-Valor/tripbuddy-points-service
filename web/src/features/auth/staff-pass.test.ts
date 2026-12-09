import { afterAll, beforeAll, beforeEach, describe, expect, test } from "bun:test";
import { ApiError } from "../../lib/api/errors";
import { loadConfig } from "../../lib/config";
import type { Session } from "./session";
import { claimsOf, renew, sessionFrom } from "./staff-pass";

const b64 = (o: unknown) => Buffer.from(JSON.stringify(o)).toString("base64url");
const jwt = (claims: object) => `${b64({ alg: "EdDSA", kid: "2026-12-1" })}.${b64(claims)}.sig`;

const session: Session = {
  accessToken: "t",
  expiresAt: 0,
  refreshToken: "r",
  backendAccess: "b",
  backendRefresh: "br",
  subject: "staff-a",
  appUser: "",
  permissions: ["bp.read"],
};

describe("claims", () => {
  test("reads sub and bp from a staff pass", () => {
    const c = claimsOf(jwt({ sub: "staff-a", bp: ["bp.read"], aud: ["points-dashboard"], exp: 1_800_000_000 }));
    expect(c).toEqual({ sub: "staff-a", appSub: "", bp: ["bp.read"] });
  });
  test("reads app_sub when a pass carries one", () => {
    const c = claimsOf(jwt({ sub: "staff-a", app_sub: "u_42", bp: [], aud: ["points-dashboard"] }));
    expect(c.appSub).toBe("u_42");
    expect(claimsOf(jwt({ sub: "staff-a", app_sub: 42, aud: ["points-dashboard"] })).appSub).toBe("");
  });
  test("a token without the dashboard audience is refused", () => {
    expect(() => claimsOf(jwt({ sub: "u1", aud: ["tripbuddy-admin"], exp: 1 }))).toThrow("points-dashboard");
    expect(() => claimsOf("not-a-token")).toThrow();
  });
  test("a staff pass and the backend sign-in open a session that ends when the pass does", () => {
    const access = jwt({ sub: "staff-a", bp: ["bp.read"], aud: "points-dashboard" });
    const staff = { access_token: access, refresh_token: "r1", expires_in: 900, refresh_expires_in: 43200 };
    expect(sessionFrom(staff, { access_token: "b1", refresh_token: "br1" }, 1_000)).toEqual({
      accessToken: access,
      expiresAt: 901_000,
      refreshToken: "r1",
      backendAccess: "b1",
      backendRefresh: "br1",
      subject: "staff-a",
      appUser: "",
      permissions: ["bp.read"],
    });
  });
});

describe("renew", () => {
  const realFetch = globalThis.fetch;
  const pass = jwt({ sub: "staff-a", bp: ["bp.read"], aud: ["points-dashboard"] });
  const staff = { success: true, data: { access_token: pass, refresh_token: "r2", expires_in: 900, refresh_expires_in: 40000 } };
  const backendRefused = { success: false, error: { code: "AUTHENTICATION_ERROR", message: "backend refused the token" } };
  let calls: { url: string; auth?: string; body: Record<string, string> }[] = [];
  let identityAnswers: { status: number; body: unknown }[] = [];

  beforeAll(async () => {
    globalThis.fetch = (async (url: string | URL, init?: RequestInit) => {
      if (String(url) === "/config.json")
        return Response.json({ backend_url: "https://backend.test", environment: "dev", runbook_url: "" });
      const headers = (init?.headers ?? {}) as Record<string, string>;
      calls.push({ url: String(url), auth: headers.Authorization, body: JSON.parse(String(init?.body)) });
      if (String(url).startsWith("https://backend.test"))
        return Response.json({ success: true, data: { access_token: "b2", refresh_token: "br2", expires_in: 7200 } });
      const next = identityAnswers.shift() ?? { status: 200, body: staff };
      return Response.json(next.body, { status: next.status });
    }) as typeof fetch;
    await loadConfig();
  });
  afterAll(() => {
    globalThis.fetch = realFetch;
  });
  beforeEach(() => {
    calls = [];
    identityAnswers = [];
  });

  test("a renewal spends the staff refresh token with the session's backend token, which it keeps", async () => {
    const s = await renew(session, undefined, () => {});
    expect(calls).toEqual([
      { url: "/api/v1/auth/staff/refresh", auth: "Bearer b", body: { refresh_token: "r", audience: "points-dashboard" } },
    ]);
    expect([s.accessToken, s.refreshToken, s.backendAccess, s.backendRefresh]).toEqual([pass, "r2", "b", "br"]);
  });

  test("a step-up whose backend token expired refreshes it at the backend once and repeats the same call", async () => {
    identityAnswers = [{ status: 401, body: backendRefused }];
    const s = await renew(session, "123456", () => {});
    expect(calls.map((c) => [c.url, c.auth, c.body.refresh_token, c.body.totp_code])).toEqual([
      ["/api/v1/auth/staff/step-up", "Bearer b", "r", "123456"],
      ["https://backend.test/api/v1/auth/refresh", undefined, "br", undefined],
      ["/api/v1/auth/staff/step-up", "Bearer b2", "r", "123456"],
    ]);
    expect([s.refreshToken, s.backendAccess, s.backendRefresh]).toEqual(["r2", "b2", "br2"]);
  });

  test("backend refreshed, repeat refused: the renewed backend pair is kept with the unspent refresh token", async () => {
    identityAnswers = [
      { status: 401, body: backendRefused },
      { status: 401, body: { success: false, error: { code: "MFA_INVALID", message: "wrong code" } } },
    ];
    const kept: Session[] = [];
    const e = await renew(session, "000000", (s) => kept.push(s)).catch((x) => x);
    expect(e).toBeInstanceOf(ApiError);
    expect(e.code).toBe("MFA_INVALID");
    expect(kept.map((s) => [s.accessToken, s.refreshToken, s.backendAccess, s.backendRefresh])).toEqual([
      ["t", "r", "b2", "br2"],
    ]);
  });

  test("any other refusal is not retried", async () => {
    identityAnswers = [
      { status: 401, body: { success: false, error: { code: "AUTH_REFRESH_TOKEN_INVALID", message: "spent" } } },
    ];
    const e = await renew(session, undefined, () => {}).catch((x) => x);
    expect(e).toBeInstanceOf(ApiError);
    expect(e.code).toBe("AUTH_REFRESH_TOKEN_INVALID");
    expect(calls).toHaveLength(1);
  });
});
