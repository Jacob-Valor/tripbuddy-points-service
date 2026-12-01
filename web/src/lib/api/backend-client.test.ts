import { afterAll, beforeAll, beforeEach, describe, expect, test } from "bun:test";
import { loadConfig } from "../config";
import { AUDIENCE, backendAuth } from "./backend-client";
import { ApiError } from "./errors";

type Call = { url: string; init?: RequestInit };
const realFetch = globalThis.fetch;
let calls: Call[] = [];
let reply: Response;

beforeAll(async () => {
  globalThis.fetch = (async (url: string | URL, init?: RequestInit) => {
    if (String(url) === "/config.json")
      return Response.json({ backend_url: "https://backend.test/base/", environment: "dev", runbook_url: "" });
    calls.push({ url: String(url), init });
    return reply;
  }) as typeof fetch;
  await loadConfig();
});
afterAll(() => {
  globalThis.fetch = realFetch;
});
beforeEach(() => {
  calls = [];
  reply = Response.json({ success: true, data: { access_token: "a", refresh_token: "r", expires_in: 3600 } });
});

const sent = () => {
  const c = calls[0] as Call;
  return { url: c.url, headers: c.init?.headers as Record<string, string>, body: JSON.parse(String(c.init?.body)) };
};

describe("backendAuth", () => {
  test("login posts the credentials to the backend's own path and returns its tokens", async () => {
    expect(await backendAuth.login("s@tripbuddy.la", "pw")).toEqual({ access_token: "a", refresh_token: "r", expires_in: 3600 });
    const s = sent();
    expect(s.url).toBe("https://backend.test/api/v1/auth/login");
    expect(s.body).toEqual({ email: "s@tripbuddy.la", password: "pw" });
    expect(s.headers.Authorization).toBeUndefined();
  });

  test("refresh sends the refresh token", async () => {
    await backendAuth.refresh("r1");
    expect(sent().body).toEqual({ refresh_token: "r1" });
    expect(sent().url).toEndWith("/api/v1/auth/refresh");
  });

  test("staffToken asks for the dashboard audience with the backend token as bearer", async () => {
    await backendAuth.staffToken("backend-access");
    const s = sent();
    expect(s.body).toEqual({ audience: AUDIENCE });
    expect(s.headers.Authorization).toBe("Bearer backend-access");
  });

  test("a wrong password surfaces as an ApiError with the backend's code", async () => {
    reply = Response.json({ success: false, error: { code: "INVALID_CREDENTIALS", message: "wrong" } }, { status: 401 });
    const e = await backendAuth.login("s@tripbuddy.la", "bad").catch((x) => x);
    expect(e).toBeInstanceOf(ApiError);
    expect([e.status, e.code]).toEqual([401, "INVALID_CREDENTIALS"]);
  });
});
