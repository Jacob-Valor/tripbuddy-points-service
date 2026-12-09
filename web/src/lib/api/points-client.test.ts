import { beforeAll, beforeEach, describe, expect, test } from "bun:test";
import type { MiddlewareCallbackParams } from "openapi-fetch";
import { setReauthPrompt } from "../../features/auth/reauth";
import { type Session, saveSession } from "../../features/auth/session";
import { staffAuth } from "./points-client";

const store = new Map<string, string>();
const session = (accessToken: string): Session => ({
  accessToken,
  expiresAt: Date.now() + 60_000,
  refreshToken: "r",
  backendAccess: "b",
  backendRefresh: "br",
  subject: "staff-a",
  appUser: "",
  permissions: ["bp.approve"],
});
const refused = (code: string) => Response.json({ success: false, error: { code, message: "no" } }, { status: 403 });

let sent: { auth: string | null; body: string }[] = [];
let prompts = 0;
let promptAnswer: () => boolean;

// Runs one request through the middleware the way openapi-fetch does: onRequest, fetch, onResponse.
async function call(first: Response, retryAnswer = Response.json({ success: true, data: { status: "approved" } })) {
  const options = {
    // Like window.fetch, it refuses to run as a method of another object.
    async fetch(this: unknown, r: Request) {
      if (this !== undefined && this !== globalThis) throw new TypeError("Illegal invocation");
      sent.push({ auth: r.headers.get("Authorization"), body: await r.text() });
      return retryAnswer;
    },
  } as unknown as MiddlewareCallbackParams["options"];
  const base = { schemaPath: "/x", params: {}, id: "1", options };
  const request = (await staffAuth.onRequest?.({
    ...base,
    request: new Request("http://localhost/api/v1/admin/adjustments/a1/approve", { method: "POST", body: '{"note":"x"}' }),
  })) as Request;
  sent.push({ auth: request.headers.get("Authorization"), body: await request.text() });
  return (await staffAuth.onResponse?.({ ...base, request, response: first })) as Response;
}

beforeAll(() => {
  globalThis.sessionStorage = {
    getItem: (k: string) => store.get(k) ?? null,
    setItem: (k: string, v: string) => void store.set(k, v),
    removeItem: (k: string) => void store.delete(k),
  } as Storage;
});
beforeEach(() => {
  store.clear();
  sent = [];
  prompts = 0;
  saveSession(session("old"));
  promptAnswer = () => {
    saveSession(session("fresh"));
    return true;
  };
  setReauthPrompt(async () => {
    prompts++;
    return promptAnswer();
  });
});

describe("staffAuth", () => {
  test("STEP_UP_REQUIRED asks for the code, then sends the same request once more with the renewed token", async () => {
    const res = await call(refused("STEP_UP_REQUIRED"));
    expect(res.status).toBe(200);
    expect(prompts).toBe(1);
    expect(sent).toEqual([
      { auth: "Bearer old", body: '{"note":"x"}' },
      { auth: "Bearer fresh", body: '{"note":"x"}' },
    ]);
  });

  test("a retry refused again is shown, not asked for a second time", async () => {
    const res = await call(refused("MFA_REQUIRED"), refused("STEP_UP_REQUIRED"));
    expect([res.status, prompts, sent.length]).toEqual([403, 1, 2]);
  });

  test("a cancelled prompt leaves the refusal and sends nothing more", async () => {
    promptAnswer = () => false;
    const res = await call(refused("STEP_UP_REQUIRED"));
    expect([res.status, sent.length]).toEqual([403, 1]);
  });

  test("other refusals never ask for the code", async () => {
    const res = await call(refused("SAME_APPROVER"));
    expect([res.status, prompts, sent.length]).toEqual([403, 0, 1]);
    expect((await call(new Response("<html>edge</html>", { status: 403 }))).status).toBe(403);
    expect(prompts).toBe(0);
  });
});
