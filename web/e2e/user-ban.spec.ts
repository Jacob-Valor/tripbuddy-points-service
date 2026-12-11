import { expect, type Page, type Request, test } from "@playwright/test";
import { signIn } from "./fixtures/login";

// Intent 0059: ban / unban call tripbuddy-backend, which is stood in for here (its routes are a
// proposal, contracts/http/backend-ban.proposal.md); the points status comes from the real cmd/admin.
test.beforeEach(async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem("lang", "en"));
});

const BAN_API = /\/api\/v1\/admin\/users\/[^/]+\/(ban|unban)$/;
const ok = (data: unknown) => ({ status: 200, contentType: "application/json", body: JSON.stringify({ success: true, data }) });

// The backend's shapes (contracts/http/backend-ban.proposal.md): a history row is keyed by its
// audit row id; rows from before the ban API have no version, reason, source or actor.
type BanState = {
  user_id: string;
  banned: boolean;
  kind: "cheating" | "timed" | null;
  until: string | null;
  version: number;
  changed_by?: string | null;
  changed_at?: string | null;
};
type BanChange = {
  id: string;
  banned: boolean;
  kind: BanState["kind"];
  until: string | null;
  reason: string | null;
  changed_by: string | null;
  changed_at: string;
  version: number | null;
  source: string | null;
};
type BanRecord = BanState & { history: BanChange[] };

const notBanned = (user: string): BanRecord => ({
  user_id: user,
  banned: false,
  kind: null,
  until: null,
  version: 3,
  changed_by: null,
  changed_at: null,
  history: [],
});

// The backend stand-in: GET answers the current record; POSTs are recorded and answered by
// `answer`. A 200 becomes the new state with its history row on top; a refusal may first apply
// `meanwhile`, a change another staff member made just before this request.
type Answer =
  | { status: 200; data: BanState }
  | { status: number; error: { code: string; message: string }; meanwhile?: BanState };
async function backend(page: Page, user: string, answer: (r: Request) => Answer, start: BanRecord = notBanned(user)) {
  const posts: Request[] = [];
  let state = start;
  const apply = (s: BanState, reason: string) => {
    const at = s.changed_at ?? new Date().toISOString();
    const row: BanChange = {
      id: crypto.randomUUID(),
      banned: s.banned,
      kind: s.kind,
      until: s.until,
      reason,
      changed_by: s.changed_by ?? "staff-e2e",
      changed_at: at,
      version: s.version,
      source: "admin_ban",
    };
    state = { ...s, changed_at: at, history: [row, ...state.history] };
  };
  await page.route(BAN_API, async (route) => {
    const r = route.request();
    if (r.method() === "GET") return route.fulfill(ok(state));
    posts.push(r);
    const a = answer(r);
    if ("data" in a) {
      apply(a.data, JSON.parse(r.postData() ?? "{}").reason);
      return route.fulfill(ok(a.data));
    }
    if (a.meanwhile) apply(a.meanwhile, "Banned by another staff member");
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
  await expect(panel.getByRole("listitem")).toHaveText([
    /^Timed ban until .* · staff-e2eAbusive messages to a vendorSource: admin_ban · version 4$/,
  ]);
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
  await expect(form.getByText(/Ban and unban need a sign-in from the last 5 minutes/)).toBeVisible();
  await expect(form.getByRole("button", { name: "Sign in again" })).toBeVisible();
  // Only a backend sign-in renews the backend token's auth_time: the code prompt never opens.
  await expect(page.getByRole("dialog")).toHaveCount(1);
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

test("unban: older rows without version, reason, source or actor read as not recorded; the unban goes on top", async ({
  page,
}) => {
  const user = `u_e2e_unban${Date.now()}`;
  const older = (n: number, changed_at: string): BanChange => ({
    id: `3f2c8a10-7b4e-4c1d-9e2a-5d6f000000${n}`,
    banned: true,
    kind: null,
    until: null,
    reason: null,
    changed_by: null,
    changed_at,
    version: null,
    source: null,
  });
  const start: BanRecord = {
    user_id: user,
    banned: true,
    kind: null,
    until: null,
    version: 0,
    changed_by: null,
    changed_at: "2026-11-10T01:00:00Z",
    history: [older(12, "2026-11-10T01:00:00Z"), older(11, "2026-11-02T01:00:00Z")],
  };
  const posts = await backend(
    page,
    user,
    () => ({ status: 200, data: { user_id: user, banned: false, kind: null, until: null, version: 1 } }),
    start,
  );
  await signIn(page, "e2e-unban", ["bp.read", "bp.ban"]);
  await expect(page.getByRole("heading", { name: "Overview" })).toBeVisible();
  await page.goto(`/users/${user}`);
  const panel = page.getByRole("region", { name: "Ban in the backend" });
  const notRecorded = (day: string) =>
    new RegExp(`^Banned${day}/11/2026 08:00 · actor not recordedNo reason recorded\\.Source not recorded$`);
  await expect(panel.getByRole("listitem")).toHaveText([notRecorded("10"), notRecorded("02")]);

  await panel.getByRole("button", { name: "Unban", exact: true }).click();
  const form = page.getByRole("dialog");
  await form.getByLabel("Reason (at least 5 characters)").fill("Appeal accepted: shared phone");
  await form.getByRole("button", { name: "Unban", exact: true }).click();
  await expect(page.getByText(/Unbanned in the backend\. Points updates shortly/)).toBeVisible();
  expect(posts).toHaveLength(1);
  const sent = posts[0] as Request;
  expect(new URL(sent.url()).pathname).toBe(`/api/v1/admin/users/${user}/unban`);
  expect(await sent.headerValue("authorization")).toBe("Bearer backend-e2e-unban-1");
  expect(await sent.headerValue("idempotency-key")).toMatch(/^[0-9a-f-]{36}$/);
  expect(JSON.parse(sent.postData() ?? "{}")).toEqual({ reason: "Appeal accepted: shared phone" });
  await expect(panel.getByText("Not banned")).toBeVisible();
  await expect(panel.getByRole("button", { name: "Ban", exact: true })).toBeVisible();
  await expect(panel.getByRole("listitem")).toHaveText([
    /^Unbanned.* · staff-e2eAppeal accepted: shared phoneSource: admin_ban · version 1$/,
    notRecorded("10"),
    notRecorded("02"),
  ]);
});

test("a refusal stays on screen after the re-read shows another staff member's ban", async ({ page }) => {
  const user = `u_e2e_race${Date.now()}`;
  const posts = await backend(page, user, () => ({
    status: 409,
    error: { code: "ALREADY_BANNED", message: "banned differently" },
    meanwhile: { user_id: user, banned: true, kind: "cheating", until: null, version: 4, changed_by: "staff-other" },
  }));
  await signIn(page, "e2e-race", ["bp.read", "bp.ban"]);
  await expect(page.getByRole("heading", { name: "Overview" })).toBeVisible();
  await page.goto(`/users/${user}`);
  // The open dialog hides the page from the accessibility tree, so the panel is found by its markup.
  const panel = page.locator('section[aria-labelledby="backend-ban-title"]');
  await page.getByRole("region", { name: "Ban in the backend" }).getByRole("button", { name: "Ban", exact: true }).click();
  const form = page.getByRole("dialog");
  await form.getByLabel("Timed ban").check();
  await form.getByLabel(/^Ends/).fill(new Date(Date.now() + 2 * 86_400_000).toISOString().slice(0, 16));
  await form.getByLabel("Reason (at least 5 characters)").fill("Abusive messages to a vendor");
  await form.getByRole("button", { name: "Ban", exact: true }).click();
  await expect(panel.getByText("Banned by another staff member")).toBeVisible();
  await expect(form.getByRole("alert")).toHaveText(
    "This user is already banned differently. To change the ban, unban first, with its own reason.",
  );
  expect(posts).toHaveLength(1);
  await form.getByRole("button", { name: "Cancel" }).click();
  await expect(
    page.getByRole("region", { name: "Ban in the backend" }).getByRole("button", { name: "Unban", exact: true }),
  ).toBeVisible();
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
