import { afterAll, beforeAll, beforeEach, describe, expect, test } from "bun:test";
import { setReauthPrompt } from "../../features/auth/reauth";
import { loadConfig } from "../config";
import { backendBan } from "./backend-ban";
import { ApiError } from "./errors";

type Call = { url: string; init?: RequestInit };
const realFetch = globalThis.fetch;
let calls: Call[] = [];
let reply: Response;
const state = { user_id: "u 1", banned: true, kind: "timed", until: "2027-01-15T17:00:00Z", version: 42 };

beforeAll(async () => {
  globalThis.fetch = (async (url: string | URL, init?: RequestInit) => {
    if (String(url) === "/config.json")
      return Response.json({ backend_url: "https://backend.test/", environment: "dev", runbook_url: "" });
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
  reply = Response.json({ success: true, data: state });
});

const sent = () => {
  const c = calls[0] as Call;
  return { url: c.url, method: c.init?.method, headers: c.init?.headers as Record<string, string>, body: c.init?.body };
};

describe("backendBan", () => {
  test("ban posts kind, until and reason with the backend token and the idempotency key", async () => {
    const body = { kind: "timed", until: "2027-01-15T17:00:00Z", reason: "Abusive messages" } as const;
    expect(await backendBan.ban("backend-access", "u 1", body, "key-1")).toEqual(state as never);
    const s = sent();
    expect([s.method, s.url]).toEqual(["POST", "https://backend.test/api/v1/admin/users/u%201/ban"]);
    expect(s.headers.Authorization).toBe("Bearer backend-access");
    expect(s.headers["Idempotency-Key"]).toBe("key-1");
    expect(s.headers["Content-Type"]).toBe("application/json");
    expect(JSON.parse(String(s.body))).toEqual(body);
  });

  test("unban posts only the reason", async () => {
    await backendBan.unban("backend-access", "u_1", "Appeal accepted", "key-2");
    const s = sent();
    expect(s.url).toEndWith("/api/v1/admin/users/u_1/unban");
    expect(s.headers["Idempotency-Key"]).toBe("key-2");
    expect(JSON.parse(String(s.body))).toEqual({ reason: "Appeal accepted" });
  });

  test("get reads the ban with no body", async () => {
    await backendBan.get("backend-access", "u_1");
    const s = sent();
    expect([s.method, s.body, s.headers["Content-Type"]]).toEqual(["GET", undefined, undefined]);
    expect(s.url).toEndWith("/api/v1/admin/users/u_1/ban");
  });

  // The authenticator-code prompt renews only the points staff pass; the backend reads auth_time from
  // its own access token, which a new backend sign-in alone renews, so the prompt would not help.
  test("STEP_UP_REQUIRED surfaces as an ApiError once, without the authenticator-code prompt", async () => {
    let prompts = 0;
    setReauthPrompt(async () => {
      prompts++;
      return true;
    });
    reply = Response.json({ success: false, error: { code: "STEP_UP_REQUIRED", message: "fresh sign-in" } }, { status: 403 });
    const e = await backendBan.ban("t", "u_1", { kind: "cheating", until: null, reason: "Fake reviews" }, "k").catch((x) => x);
    setReauthPrompt(null);
    expect(e).toBeInstanceOf(ApiError);
    expect([e.status, e.code, calls.length, prompts]).toEqual([403, "STEP_UP_REQUIRED", 1, 0]);
  });
});
