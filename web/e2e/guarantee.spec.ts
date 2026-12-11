import { expect, type Page, test } from "@playwright/test";
import { CODE, signIn } from "./fixtures/login";

// Intent 0044 req. 12: the Guarantee page. The month read is real (cmd/admin as points_admin) where
// the stack has no line; the lines are stood in for elsewhere, and each test checks what the screen
// sends. The step-up test sends its approval to the real cmd/admin.
const month = "2027-01";
const line = (user_id: string, over: Record<string, unknown> = {}) => ({
  user_id,
  month,
  posts: 9,
  earned_lak: 100_000,
  guarantee_lak: 150_000,
  topup_lak: 50_000,
  outcome: "pending",
  decided_by: null,
  decided_at: null,
  reason: null,
  entry_id: null,
  ...over,
});
const view = (lines: unknown[], switch_on = true) => ({
  month,
  switch_on,
  lines,
  totals: {
    approved_count: 1,
    approved_lak: 30_000,
    pending_count: 2,
    pending_lak: 100_000,
    max_approved_lines: 10,
    month_cap_lak: 1_500_000,
  },
});
const ok = (data: unknown) => ({ status: 200, contentType: "application/json", body: JSON.stringify({ success: true, data }) });
const refuse = (status: number, code: string, message: string) => ({
  status,
  contentType: "application/json",
  body: JSON.stringify({ success: false, error: { code, message } }),
});
const toasts = (page: Page) => page.getByRole("region", { name: /^Notifications/ });

type Answer = { status: number; contentType: string; body: string };

// Stands in for the month read and the two decisions; returns the decision bodies sent, by path.
async function stand(page: Page, read: () => unknown, decide?: (path: string) => Answer) {
  const sent: Record<string, unknown> = {};
  await page.route(new RegExp(`/api/v1/admin/guarantee/${month}$`), (r) => r.fulfill(ok(read())));
  if (decide) {
    await page.route(/\/api\/v1\/admin\/guarantee\/[0-9-]+\/lines\/[^/]+\/(approve|exclude)$/, (r) => {
      const path = new URL(r.request().url()).pathname;
      sent[path] = r.request().postDataJSON() ?? null;
      return r.fulfill(decide(path));
    });
  }
  return sent;
}

async function open(page: Page, sub: string, bp: string[]) {
  await page.addInitScript(() => localStorage.setItem("lang", "en"));
  await signIn(page, sub, bp);
  await expect(page.locator("#sidebar")).toBeVisible();
  await page.goto(`/guarantee?month=${month}`);
}

const previousLaoMonth = () => {
  const lao = new Date(Date.now() + 7 * 3_600_000);
  return new Date(Date.UTC(lao.getUTCFullYear(), lao.getUTCMonth() - 1, 1)).toISOString().slice(0, 7);
};

for (const lang of ["en", "lo"] as const) {
  test(`the guarantee page reads the previous Lao month from the staff API and says it has no line (${lang})`, async ({
    page,
  }) => {
    const errors: string[] = [];
    page.on("console", (m) => {
      // The month's 404 is the answer the page shows; the browser logs every 4xx resource.
      if (m.type() === "error" && !m.location().url.includes("/api/v1/admin/guarantee/")) errors.push(m.text());
    });
    await page.addInitScript((l) => localStorage.setItem("lang", l), lang);
    await signIn(page, `e2e-guarantee-${lang}`, ["bp.read"]);
    await expect(page.locator("#sidebar")).toBeVisible();
    const prev = previousLaoMonth();
    const read = page.waitForResponse((r) => r.url().endsWith(`/api/v1/admin/guarantee/${prev}`));
    const name = lang === "en" ? "Guarantee" : "ການຮັບປະກັນ";
    await page.locator("#sidebar").getByRole("link", { name, exact: true }).click();
    expect((await read).status()).toBe(404);
    const main = page.getByRole("main");
    await expect(main.getByRole("heading", { level: 1, name })).toBeVisible();
    await expect(
      main.getByText(
        lang === "en"
          ? `No guarantee lines for ${prev}. Either cmd/guarantee has not run for it yet, or no Founding Creator had it as a guarantee month.`
          : `ບໍ່ມີລາຍການຮັບປະກັນສຳລັບ ${prev}. cmd/guarantee ອາດຍັງບໍ່ໄດ້ແລ່ນສຳລັບເດືອນນີ້, ຫຼື ບໍ່ມີຄຣີເອເຕີຜູ້ບຸກເບີກຄົນໃດທີ່ມີເດືອນນີ້ເປັນເດືອນຮັບປະກັນ.`,
        { exact: true },
      ),
    ).toBeVisible();
    expect(errors).toEqual([]);
  });
}

test("a month's lines: totals, Approve and Exclude on someone else's pending line only, then an approval", async ({ page }) => {
  let approved = false;
  const sent = await stand(
    page,
    () =>
      view([
        line(
          "u_g_pending",
          approved ? { outcome: "approved", decided_by: "e2e-g-a", decided_at: "2027-02-15T03:00:00Z", entry_id: 77 } : {},
        ),
        line("e2e-g-a", { topup_lak: 50_000 }),
        line("u_g_paid", {
          earned_lak: 120_000,
          topup_lak: 30_000,
          outcome: "approved",
          decided_by: "e2e-g-b",
          decided_at: "2027-02-15T03:00:00Z",
          entry_id: 9,
        }),
        line("u_g_few", { posts: 7, topup_lak: null, outcome: "too_few_posts" }),
      ]),
    () => {
      approved = true;
      return ok(
        line("u_g_pending", { outcome: "approved", decided_by: "e2e-g-a", decided_at: "2027-02-15T03:00:00Z", entry_id: 77 }),
      );
    },
  );
  await open(page, "e2e-g-a", ["bp.read", "bp.approve"]);
  const main = page.getByRole("main");
  await expect(main.getByText("Guarantee on", { exact: true })).toBeVisible();
  await expect(main.getByText("Approved: 1 of 10 lines, 30,000 LAK of 1,500,000 LAK", { exact: true })).toBeVisible();
  await expect(main.getByText("Pending: 2 lines, 100,000 LAK", { exact: true })).toBeVisible();
  await expect(main.getByText("Too few posts", { exact: true })).toBeVisible();
  await expect(main.getByText("Your own line: someone else decides it.", { exact: true })).toBeVisible();
  await expect(main.getByRole("button", { name: "Approve" })).toHaveCount(1);
  await expect(main.getByRole("button", { name: "Exclude" })).toHaveCount(1);

  await main.getByRole("button", { name: "Approve" }).click();
  const dialog = page.getByRole("dialog", { name: "Approve this top-up?" });
  await expect(
    dialog.getByText("u_g_pending, 2027-01: top-up 50,000 LAK (100,000 LAK earned of 150,000 LAK, 9 eligible posts)", {
      exact: true,
    }),
  ).toBeVisible();
  await dialog.getByRole("button", { name: "Approve" }).click();
  await expect(
    toasts(page).getByText("Top-up approved: it is owed and joins the next payout batch.", { exact: true }),
  ).toBeVisible();
  expect(sent).toEqual({ [`/api/v1/admin/guarantee/${month}/lines/u_g_pending/approve`]: null });
  await expect(main.getByRole("button", { name: "Approve" })).toHaveCount(0);
});

test("refusals keep the server's words and say what they mean: GUARANTEE_LIMIT, GUARANTEE_OFF, GUARANTEE_LINE_DECIDED", async ({
  page,
}) => {
  const answers = [
    refuse(409, "GUARANTEE_LIMIT", "approving would pass the limit of 10 creators with an approved top-up"),
    refuse(409, "GUARANTEE_OFF", "the Founding Creator guarantee is switched off (kill switch creator.guarantee)"),
    refuse(409, "GUARANTEE_LINE_DECIDED", "this guarantee line is already decided"),
  ];
  await stand(
    page,
    () => view([line("u_g_pending")]),
    () => answers.shift() ?? refuse(500, "INTERNAL", "unexpected"),
  );
  await open(page, "e2e-g-r", ["bp.read", "bp.approve"]);
  const main = page.getByRole("main");
  await main.getByRole("button", { name: "Approve" }).click();
  const dialog = page.getByRole("dialog", { name: "Approve this top-up?" });
  await dialog.getByRole("button", { name: "Approve" }).click();
  await expect(dialog.getByRole("alert")).toHaveText(
    "GUARANTEE_LIMIT: approving would pass the limit of 10 creators with an approved top-up — The guarantee's limits allow at most 10 approved lines and 1,500,000 LAK a month, 6 top-ups per creator and 10 creators ever.",
  );
  await dialog.getByRole("button", { name: "Approve" }).click();
  await expect(dialog.getByRole("alert")).toHaveText(
    "GUARANTEE_OFF: the Founding Creator guarantee is switched off (kill switch creator.guarantee) — Turn kill switch creator.guarantee on first, or exclude the line.",
  );
  await dialog.getByRole("button", { name: "Cancel" }).click();

  await main.getByRole("button", { name: "Exclude" }).click();
  const exclude = page.getByRole("dialog", { name: "Exclude this month?" });
  await exclude.getByRole("textbox").fill("eight near-empty posts");
  await exclude.getByRole("button", { name: "Exclude" }).click();
  await expect(exclude.getByRole("alert")).toHaveText(
    "GUARANTEE_LINE_DECIDED: this guarantee line is already decided — Someone already decided this line; the month has been read again.",
  );
});

test("GUARANTEE_LINE_DECIDED with the decided line on the re-read: the dialog keeps the refusal until it is closed", async ({
  page,
}) => {
  const decided: Record<string, Record<string, unknown>> = {};
  const other = { decided_by: "e2e-g-other", decided_at: "2027-02-15T03:00:00Z" };
  await stand(
    page,
    () => view(["u_g_a", "u_g_b"].map((u) => line(u, decided[u]))),
    (path) => {
      if (path.endsWith("/u_g_a/approve")) decided.u_g_a = { ...other, outcome: "excluded", reason: "fraud review" };
      else decided.u_g_b = { ...other, outcome: "approved", entry_id: 78 };
      return refuse(409, "GUARANTEE_LINE_DECIDED", "this guarantee line is already decided");
    },
  );
  await open(page, "e2e-g-d", ["bp.read", "bp.approve"]);
  // The open dialog hides the page (main included) from the accessibility tree: rows are found by tag.
  const row = (user: string) => page.locator("main tr").filter({ hasText: user });
  const refusal =
    "GUARANTEE_LINE_DECIDED: this guarantee line is already decided — Someone already decided this line; the month has been read again.";

  await row("u_g_a").getByRole("button", { name: "Approve" }).click();
  const approve = page.getByRole("dialog", { name: "Approve this top-up?" });
  await approve.getByRole("button", { name: "Approve" }).click();
  await expect(row("u_g_a").getByText("Excluded", { exact: true })).toBeVisible();
  await expect(approve.getByRole("alert")).toHaveText(refusal);
  await expect(row("u_g_a").locator("button")).toHaveCount(0);
  await approve.getByRole("button", { name: "Cancel" }).click();
  await expect(approve).toHaveCount(0);

  await row("u_g_b").getByRole("button", { name: "Exclude" }).click();
  const exclude = page.getByRole("dialog", { name: "Exclude this month?" });
  await exclude.getByRole("textbox").fill("eight near-empty posts");
  await exclude.getByRole("button", { name: "Exclude" }).click();
  await expect(row("u_g_b").getByText("Approved", { exact: true })).toBeVisible();
  await expect(exclude.getByRole("alert")).toHaveText(refusal);
  await exclude.getByRole("button", { name: "Cancel" }).click();
  await expect(exclude).toHaveCount(0);
  await expect(page.locator("main tr button")).toHaveCount(0);
});

test("GUARANTEE_OFF with the switch off on the re-read: the dialog keeps the refusal, then only Exclude is left", async ({
  page,
}) => {
  let switchOn = true;
  await stand(
    page,
    () => view([line("u_g_pending")], switchOn),
    () => {
      switchOn = false;
      return refuse(409, "GUARANTEE_OFF", "the Founding Creator guarantee is switched off (kill switch creator.guarantee)");
    },
  );
  await open(page, "e2e-g-off", ["bp.read", "bp.approve"]);
  const main = page.getByRole("main");
  await main.getByRole("button", { name: "Approve" }).click();
  const approve = page.getByRole("dialog", { name: "Approve this top-up?" });
  await approve.getByRole("button", { name: "Approve" }).click();
  await expect(page.getByText("Guarantee off", { exact: true })).toBeVisible();
  await expect(approve.getByRole("alert")).toHaveText(
    "GUARANTEE_OFF: the Founding Creator guarantee is switched off (kill switch creator.guarantee) — Turn kill switch creator.guarantee on first, or exclude the line.",
  );
  await approve.getByRole("button", { name: "Cancel" }).click();
  await expect(main.getByRole("button", { name: "Approve" })).toHaveCount(0);
  await expect(main.getByRole("button", { name: "Exclude" })).toHaveCount(1);
});

// Any refetch can move rows: the guarantee job adds a line that sorts before the open one while
// the Approve dialog is open. The dialog keeps its line and approves that line.
test("a line added before the open one on a refetch: the Approve dialog keeps its line", async ({ page }) => {
  let added = false;
  const sent = await stand(
    page,
    () => view([...(added ? [line("u_g_a")] : []), line("u_g_b")]),
    () => ok(line("u_g_b", { outcome: "approved", decided_by: "e2e-g-add", decided_at: "2027-02-15T03:00:00Z", entry_id: 79 })),
  );
  await page.clock.install();
  await open(page, "e2e-g-add", ["bp.read", "bp.approve"]);
  const row = (user: string) => page.locator("main tr").filter({ hasText: user });
  await row("u_g_b").getByRole("button", { name: "Approve" }).click();
  const approve = page.getByRole("dialog", { name: "Approve this top-up?" });
  await expect(approve).toContainText("u_g_b, 2027-01");

  added = true;
  const refetch = page.waitForResponse((r) => r.url().endsWith(`/api/v1/admin/guarantee/${month}`));
  await page.clock.fastForward("00:30");
  await page.evaluate(() => window.dispatchEvent(new Event("visibilitychange")));
  await refetch;
  await expect(row("u_g_a")).toHaveCount(1);
  await expect(approve).toContainText("u_g_b, 2027-01");
  await approve.getByRole("button", { name: "Approve" }).click();
  await expect(approve).toHaveCount(0);
  expect(Object.keys(sent)).toEqual([`/api/v1/admin/guarantee/${month}/lines/u_g_b/approve`]);
});

// A line is its user in its month: browser Back while the Approve dialog is open shows another
// month with a pending line of the same user. That other month's line is never approved.
test("Back to another month with the same user's pending line: the open Approve never approves that month", async ({ page }) => {
  const months: Record<string, unknown> = {
    "2027-01": { ...view([line("u_g_same", { topup_lak: 40_000 })]), month: "2027-01" },
    "2027-02": { ...view([line("u_g_same", { month: "2027-02" })]), month: "2027-02" },
  };
  const sent: string[] = [];
  await page.route(/\/api\/v1\/admin\/guarantee\/2027-0[12]$/, (r) =>
    r.fulfill(ok(months[new URL(r.request().url()).pathname.slice(-7)])),
  );
  await page.route(/\/api\/v1\/admin\/guarantee\/[0-9-]+\/lines\/u_g_same\/approve$/, (r) => {
    sent.push(new URL(r.request().url()).pathname);
    return r.fulfill(refuse(409, "GUARANTEE_LINE_DECIDED", "this guarantee line is already decided"));
  });
  await open(page, "e2e-g-back", ["bp.read", "bp.approve"]);
  const main = page.getByRole("main");
  await expect(main.getByText("40,000 LAK", { exact: true })).toBeVisible();
  await main.getByLabel("Month").fill("2027-02");
  await main.getByRole("button", { name: "Show" }).click();
  await expect(main.getByText("50,000 LAK", { exact: true })).toBeVisible();
  await main.getByRole("button", { name: "Approve" }).click();
  const approve = page.getByRole("dialog", { name: "Approve this top-up?" });
  await expect(approve).toContainText("u_g_same, 2027-02");

  await page.goBack();
  await expect(page.locator("main").getByText("40,000 LAK", { exact: true })).toBeVisible();
  if ((await approve.count()) > 0) {
    await approve.getByRole("button", { name: "Approve" }).click();
    await expect.poll(() => sent.length).toBe(1);
  }
  expect(sent.filter((p) => !p.includes("/2027-02/"))).toEqual([]);
});

test("switch off: only Exclude, which needs a reason and sends it", async ({ page }) => {
  const sent = await stand(
    page,
    () => view([line("u_g_pending")], false),
    () =>
      ok(
        line("u_g_pending", {
          outcome: "excluded",
          decided_by: "e2e-g-x",
          decided_at: "2027-02-15T03:00:00Z",
          reason: "fraud review",
        }),
      ),
  );
  await open(page, "e2e-g-x", ["bp.read", "bp.approve"]);
  const main = page.getByRole("main");
  await expect(main.getByText("Guarantee off", { exact: true })).toBeVisible();
  await expect(
    main.getByText("Kill switch creator.guarantee is off: pending lines can be excluded, not approved.", { exact: false }),
  ).toBeVisible();
  await expect(main.getByRole("button", { name: "Approve" })).toHaveCount(0);
  await main.getByRole("button", { name: "Exclude" }).click();
  const exclude = page.getByRole("dialog", { name: "Exclude this month?" });
  await exclude.getByRole("textbox").fill("no");
  await exclude.getByRole("button", { name: "Exclude" }).click();
  await expect(exclude.getByRole("textbox")).toHaveAttribute("aria-invalid", "true");
  expect(sent).toEqual({});
  await exclude.getByRole("textbox").fill("fraud review");
  await exclude.getByRole("button", { name: "Exclude" }).click();
  await expect(toasts(page).getByText("Month excluded: nothing is owed.", { exact: true })).toBeVisible();
  expect(sent).toEqual({ [`/api/v1/admin/guarantee/${month}/lines/u_g_pending/exclude`]: { reason: "fraud review" } });
});

test("a stale sign-in: the real staff API asks for the code, and the same approval reaches it again", async ({ page }) => {
  await page.route(new RegExp(`/api/v1/admin/guarantee/${month}$`), (r) => r.fulfill(ok(view([line("u_g_nobody")]))));
  await page.addInitScript(() => localStorage.setItem("lang", "en"));
  const identity = await signIn(page, "e2e-g-stale", ["bp.read", "bp.approve"], { authAgeSeconds: 600 });
  await expect(page.locator("#sidebar")).toBeVisible();
  await page.goto(`/guarantee?month=${month}`);
  await page.getByRole("main").getByRole("button", { name: "Approve" }).click();
  const approve = page.getByRole("dialog", { name: "Approve this top-up?" });
  const stepUp = page.getByRole("dialog", { name: "Confirm it's you" });
  await approve.getByRole("button", { name: "Approve" }).click();
  await stepUp.getByRole("button", { name: "Cancel" }).click();
  await expect(approve.getByRole("alert")).toHaveText("Confirm with your authenticator code and try again.");

  await approve.getByRole("button", { name: "Approve" }).click();
  await stepUp.getByLabel("Authenticator code").fill(CODE);
  await stepUp.getByRole("button", { name: "Confirm" }).click();
  // The real cmd/admin passed the step-up guard and looked for the line: the stack has none.
  await expect(approve.getByRole("alert")).toHaveText("NOT_FOUND: guarantee line not found");
  expect(identity.filter((c) => c === "staff/step-up")).toHaveLength(1);
});
