import { expect, type Page, type Request, test } from "@playwright/test";
import { signIn } from "./fixtures/login";

// Intent 0059: ban / unban call tripbuddy-backend, which is stood in for here (its routes are a
// proposal, contracts/http/backend-ban.proposal.md); the points status comes from the real cmd/admin.
test.beforeEach(async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem("lang", "en"));
});

const BAN_API = /\/api\/v1\/admin\/users\/[^/]+\/(ban|unban)$/;
const ok = (data: unknown) => ({ status: 200, contentType: "application/json", body: JSON.stringify({ success: true, data }) });
const notBanned = (user: string) => ({
  user_id: user,
  banned: false,
  kind: null,
  until: null,
  version: 3,
  changed_by: null,
  changed_at: null,
  history: [],
});

// The backend stand-in: GET answers `state`; POSTs are recorded and answered by `answer` (data for a
// 200, an error envelope otherwise); a 200 becomes the new state.
type Answer = { status: 200; data: object } | { status: number; error: { code: string; message: string } };
async function backend(page: Page, user: string, answer: (r: Request) => Answer) {
  const posts: Request[] = [];
  let state: unknown = notBanned(user);
  await page.route(BAN_API, async (route) => {
    const r = route.request();
    if (r.method() === "GET") return route.fulfill(ok(state));
    posts.push(r);
    const a = answer(r);
    if ("data" in a) {
      state = { ...a.data, history: [] };
      return route.fulfill(ok(a.data));
    }
    return route.fulfill({
      status: a.status,
      contentType: "application/json",
      body: JSON.stringify({ success: false, error: a.error }),
    });
  });
  return posts;
}

test("a timed ban is sent to the backend with an idempotency key and the panel shows it", async ({ page }) => {
  const user = `u_e2e_ban${Date.now()}`;
  const posts = await backend(page, user, (r) => ({
    status: 200,
    data: { user_id: user, banned: true, kind: "timed", until: JSON.parse(r.postData() ?? "{}").until, version: 4 },
  }));
  await signIn(page, "e2e-ban", ["bp.read", "bp.ban"]);
  await expect(page.getByRole("heading", { name: "Overview" })).toBeVisible();
  await page.goto(`/users/${user}`);
  const panel = page.getByRole("region", { name: "Ban in the backend" });
  await expect(panel.getByText("Not banned")).toBeVisible();
  await expect(panel.getByText("No ban changes yet.")).toBeVisible();

  await panel.getByRole("button", { name: "Ban", exact: true }).click();
  const form = page.getByRole("dialog");
  await form.getByLabel("Timed ban").check();
  await form.getByLabel(/^Ends/).fill("2099-01-01T00:00");
  await form.getByLabel("Reason (at least 5 characters)").fill("Abusive messages to a vendor");
  await form.getByRole("button", { name: "Ban", exact: true }).click();
  await expect(form.getByText("The end can be at most 365 days ahead.")).toBeVisible();
  expect(posts).toHaveLength(0);

  const end = new Date(Date.now() + 7 * 86_400_000 + 7 * 3_600_000).toISOString().slice(0, 16); // a week ahead, Lao time
  await form.getByLabel(/^Ends/).fill(end);
  await form.getByRole("button", { name: "Ban", exact: true }).click();
  await expect(page.getByText(/Banned in the backend\. Points updates shortly/)).toBeVisible();
  expect(posts).toHaveLength(1);
  const sent = posts[0] as Request;
  // The backend access token the session keeps from its sign-in (fixtures/login.ts: first login).
  expect(await sent.headerValue("authorization")).toBe("Bearer backend-e2e-ban-1");
  expect(await sent.headerValue("idempotency-key")).toMatch(/^[0-9a-f-]{36}$/);
  expect(JSON.parse(sent.postData() ?? "{}")).toMatchObject({ kind: "timed", reason: "Abusive messages to a vendor" });
  await expect(panel.getByRole("button", { name: "Unban", exact: true })).toBeVisible();
  await expect(panel.getByText("Timed ban")).toBeVisible();
});

test("a cheating ban asks to confirm; STEP_UP_REQUIRED offers signing in again and a retry reuses the key", async ({ page }) => {
  const user = `u_e2e_cheat${Date.now()}`;
  const posts = await backend(page, user, () => ({
    status: 403,
    error: { code: "STEP_UP_REQUIRED", message: "fresh sign-in needed" },
  }));
  await signIn(page, "e2e-cheat", ["bp.read", "bp.ban"]);
  await expect(page.getByRole("heading", { name: "Overview" })).toBeVisible();
  await page.goto(`/users/${user}`);
  const panel = page.getByRole("region", { name: "Ban in the backend" });
  await panel.getByRole("button", { name: "Ban", exact: true }).click();
  const form = page.getByRole("dialog");
  await form.getByLabel("Ban for cheating").check();
  await form.getByLabel("Reason (at least 5 characters)").fill("Fake reviews from 6 accounts");
  await form.getByRole("button", { name: "Ban", exact: true }).click();
  await expect(form.getByText(`Ban ${user} for cheating?`)).toBeVisible();
  expect(posts).toHaveLength(0);

  await form.getByRole("button", { name: "Yes, ban for cheating" }).click();
  await expect(form.getByText(/Banning needs a fresh sign-in/)).toBeVisible();
  await expect(form.getByRole("button", { name: "Sign in again" })).toBeVisible();
  await form.getByRole("button", { name: "Yes, ban for cheating" }).click();
  await expect.poll(() => posts.length).toBe(2);
  const keys = await Promise.all(posts.map((p) => p.headerValue("idempotency-key")));
  expect(keys[0]).toBe(keys[1] as string);
  expect(JSON.parse(posts[0]?.postData() ?? "{}")).toEqual({
    kind: "cheating",
    until: null,
    reason: "Fake reviews from 6 accounts",
  });
});

test("without bp.ban there is no ban panel and no backend call", async ({ page }) => {
  const user = `u_e2e_noban${Date.now()}`;
  let calls = 0;
  await page.route(BAN_API, (route) => {
    calls++;
    return route.fulfill(ok(notBanned(user)));
  });
  await signIn(page, "e2e-noban", ["bp.read"]);
  await expect(page.getByRole("heading", { name: "Overview" })).toBeVisible();
  await page.goto(`/users/${user}`);
  await expect(page.getByRole("heading", { name: "User status" })).toBeVisible();
  await expect(page.getByRole("region", { name: "Ban in the backend" })).toHaveCount(0);
  expect(calls).toBe(0);
});
