import { expect, type Page, test } from "@playwright/test";
import { signIn } from "./fixtures/login";

// Intent 0043: the creator payout screens with the payout routes stood in for (real cmd/admin signs
// the staff in and answers /me): build, a second person's approval, the file, the transfer records
// and the holds. Each test checks what the screen sends.
const ok = (data: unknown, status = 200) => ({
  status,
  contentType: "application/json",
  body: JSON.stringify({ success: true, data }),
});
const id = "8f14e45f-ceea-467a-9575-3b1a6c1b2f0a";
const line = {
  batch_id: id,
  user_id: "u_e2e_pay",
  gross_lak: 180_000,
  withholding_lak: 0,
  net_lak: 180_000,
  bank: "BCEL",
  account_last4: "7654",
  paid_anyway: false,
  deletion: false,
  late: false,
  released_hold_id: "5d84544c-6694-41ce-b626-98c1a062913d",
  status: "open",
  cancel_cause: null,
  export_id: null,
  payout_entry_id: null,
  bank_reference: null,
  failed_reason: null,
  confirm_reason: null,
  recorded_by: null,
  recorded_at: null,
};
const batch = (over: Record<string, unknown> = {}) => ({
  id,
  kind: "monthly",
  period_month: "2026-10",
  status: "pending",
  line_count: 1,
  total_lak: 180_000,
  approved_total_lak: null,
  requested_by: "e2e-pay-a",
  requested_at: "2026-11-21T03:00:00Z",
  decided_by: null,
  decided_at: null,
  decision_reason: null,
  closed_at: null,
  expires_at: "2026-11-24T03:00:00Z",
  lines: [line],
  exports: [],
  ...over,
});

async function stand(page: Page, routes: [RegExp, (body: unknown) => unknown][]): Promise<Record<string, unknown>> {
  const sent: Record<string, unknown> = {};
  for (const [re, answer] of routes) {
    await page.route(re, (r) => {
      const body = r.request().postDataJSON() as unknown;
      if (r.request().method() === "POST") sent[new URL(r.request().url()).pathname] = body;
      return r.fulfill(ok(answer(body), r.request().method() === "POST" && /payouts$/.test(r.request().url()) ? 201 : 200));
    });
  }
  return sent;
}

test("build: candidates by reason, the open-dispute warning, then the batch waits for a second person", async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem("lang", "en"));
  const sent = await stand(page, [
    [/\/api\/v1\/admin\/payouts\?limit=200$/, () => []],
    [
      /\/api\/v1\/admin\/payouts\/candidates\?/,
      () => ({
        period_month: "2026-10",
        kind: "monthly",
        line_count: 1,
        total_lak: 180_000,
        lines: [{ ...line, batch_id: "" }],
        left_out: [
          { user_id: "u_wait", reason: "not_payout_ready", owed_lak: 120_000 },
          { user_id: "u_small", reason: "below_minimum", owed_lak: 40_000 },
        ],
        open_disputes: 2,
      }),
    ],
    [/\/api\/v1\/admin\/payouts$/, () => batch()],
    [new RegExp(`/api/v1/admin/payouts/${id}$`), () => batch()],
  ]);
  await signIn(page, "e2e-pay-a", ["bp.read", "bp.payout", "bp.approve"]);
  await page.locator("#sidebar").getByRole("link", { name: "Creator payouts" }).click();
  await page.getByLabel("Month").fill("2026-10");
  await page.getByRole("button", { name: "Show candidates" }).click();
  await expect(page.getByText("2 creator disputes are still open for this month.")).toBeVisible();
  await expect(page.getByText("Identity check not passed")).toBeVisible();
  await expect(page.getByText("Below the minimum", { exact: true })).toBeVisible();
  await expect(page.getByText("Hold released since the last payment")).toBeVisible();
  await page.getByRole("button", { name: "Build batch" }).click();
  await expect(page).toHaveURL(new RegExp(`/payouts/${id}$`));
  expect(sent["/api/v1/admin/payouts"]).toEqual({ month: "2026-10", kind: "monthly" });
  await expect(page.getByText("Payout batches need a second person")).toBeVisible();
  await expect(page.getByRole("button", { name: "Withdraw" })).toBeVisible();
  await expect(page.getByRole("button", { name: "Approve" })).toHaveCount(0);
});

test("a second person approves the total shown", async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem("lang", "en"));
  const sent = await stand(page, [
    [new RegExp(`/api/v1/admin/payouts/${id}$`), () => batch()],
    [new RegExp(`/api/v1/admin/payouts/${id}/approve$`), () => batch({ status: "approved", approved_total_lak: 180_000 })],
  ]);
  await signIn(page, "e2e-pay-b", ["bp.read", "bp.payout", "bp.approve"]);
  await expect(page.locator("#sidebar")).toBeVisible();
  await page.goto(`/payouts/${id}`);
  await page.getByRole("button", { name: "Approve" }).click();
  const dialog = page.getByRole("dialog", { name: "Approve payout batch" });
  await expect(dialog.getByText("1 lines for 2026-10, total 180,000")).toBeVisible();
  await dialog.getByRole("button", { name: "Approve" }).click();
  await expect(page.getByText("Batch approved.")).toBeVisible();
  expect(sent[`/api/v1/admin/payouts/${id}/approve`]).toEqual({ expected_total_lak: 180_000 });
});

test("approved: download the file, record a transfer; an approver confirms a failed one", async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem("lang", "en"));
  const exported = { ...line, export_id: "e7e7e7e7-0000-4000-8000-000000000001" };
  const failed = { ...exported, user_id: "u_failed", status: "failed", failed_reason: "account closed" };
  const approved = batch({
    status: "approved",
    approved_total_lak: 360_000,
    total_lak: 360_000,
    line_count: 2,
    lines: [exported, failed],
    exports: [
      {
        id: exported.export_id,
        batch_id: id,
        format: "csv",
        row_count: 2,
        file_gross_lak: 360_000,
        file_net_lak: 360_000,
        file_sha256: "a".repeat(64),
        matched: true,
        exported_by: "e2e-pay-b",
        exported_at: "2026-11-22T03:00:00Z",
      },
    ],
  });
  const sent = await stand(page, [
    [new RegExp(`/api/v1/admin/payouts/${id}$`), () => approved],
    [/\/api\/v1\/admin\/payouts\/holds$/, () => ({ holds: [], waiting: { period_month: null, total_lak: 0, creators: [] } })],
    [new RegExp(`/api/v1/admin/payouts/${id}/lines/u_e2e_pay/paid$`), () => ({ ...exported, status: "paid" })],
    [new RegExp(`/api/v1/admin/payouts/${id}/lines/u_failed/paid$`), () => ({ ...failed, status: "paid" })],
  ]);
  await page.route(new RegExp(`/api/v1/admin/payouts/${id}/export.csv$`), (r) =>
    r.fulfill({
      status: 200,
      contentType: "text/csv; charset=utf-8",
      headers: { "Content-Disposition": 'attachment; filename="payout-2026-10-8f14e45f.csv"' },
      body: "batch_id\n",
    }),
  );
  await signIn(page, "e2e-pay-b", ["bp.read", "bp.payout", "bp.approve"]);
  await expect(page.locator("#sidebar")).toBeVisible();
  await page.goto(`/payouts/${id}`);
  await expect(page.getByText("Matches the approved total")).toBeVisible();
  await expect(page.getByText("0 paid · 1 failed · 0 cancelled · 1 open")).toBeVisible();
  const download = page.waitForEvent("download");
  await page.getByRole("button", { name: "Download file" }).click();
  expect((await download).suggestedFilename()).toBe("payout-2026-10-8f14e45f.csv");

  const rows = page.getByRole("table", { name: "Lines" }).getByRole("row");
  await rows.filter({ hasText: "u_e2e_pay" }).getByRole("button", { name: "Paid" }).click();
  await page.getByRole("dialog").getByLabel("Bank reference").fill("BCEL-FT-001");
  await page.getByRole("dialog").getByRole("button", { name: "Paid" }).click();
  await expect(page.getByText("u_e2e_pay: transfer recorded.")).toBeVisible();
  expect(sent[`/api/v1/admin/payouts/${id}/lines/u_e2e_pay/paid`]).toEqual({ bank_reference: "BCEL-FT-001" });

  await rows.filter({ hasText: "u_failed" }).getByRole("button", { name: "Confirm transfer already made" }).click();
  const confirm = page.getByRole("dialog");
  await confirm.getByLabel("Bank reference").fill("BCEL-FT-002");
  await confirm.getByLabel(/^Reason/).fill("landed after all, bank statement");
  await confirm.getByRole("button", { name: "Confirm transfer already made" }).click();
  await expect(page.getByText("u_failed: transfer recorded.")).toBeVisible();
  expect(sent[`/api/v1/admin/payouts/${id}/lines/u_failed/paid`]).toEqual({
    bank_reference: "BCEL-FT-002",
    confirm_reason: "landed after all, bank statement",
  });
});

test("a plain record refused CREATOR_HELD (banned, hold released): the approver confirms on the line", async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem("lang", "en"));
  const exported = { ...line, user_id: "u_still_banned", export_id: "e7e7e7e7-0000-4000-8000-000000000002" };
  const approved = batch({ status: "approved", approved_total_lak: 180_000, lines: [exported] });
  await stand(page, [
    [new RegExp(`/api/v1/admin/payouts/${id}$`), () => approved],
    [/\/api\/v1\/admin\/payouts\/holds$/, () => ({ holds: [], waiting: { period_month: null, total_lak: 0, creators: [] } })],
  ]);
  const bodies: unknown[] = [];
  await page.route(new RegExp(`/api/v1/admin/payouts/${id}/lines/u_still_banned/paid$`), (r) => {
    const body = r.request().postDataJSON() as { confirm_reason?: string };
    bodies.push(body);
    return body.confirm_reason
      ? r.fulfill(ok({ ...exported, status: "paid" }))
      : r.fulfill({
          status: 409,
          contentType: "application/json",
          body: JSON.stringify({ success: false, error: { code: "CREATOR_HELD", message: "creator is held or banned" } }),
        });
  });
  await signIn(page, "e2e-pay-b", ["bp.read", "bp.payout", "bp.approve"]);
  await expect(page.locator("#sidebar")).toBeVisible();
  await page.goto(`/payouts/${id}`);

  const row = page.getByRole("table", { name: "Lines" }).getByRole("row").filter({ hasText: "u_still_banned" });
  await expect(row.getByRole("button", { name: "Confirm transfer already made" })).toHaveCount(0);
  await row.getByRole("button", { name: "Paid" }).click();
  await page.getByRole("dialog").getByLabel("Bank reference").fill("BCEL-FT-003");
  await page.getByRole("dialog").getByRole("button", { name: "Paid" }).click();
  await expect(page.getByRole("dialog").getByText("CREATOR_HELD: creator is held or banned")).toBeVisible();
  await expect(
    page.getByRole("dialog").getByText(/an approver can record it with “Confirm transfer already made”/),
  ).toBeVisible();
  await page.getByRole("dialog").getByRole("button", { name: "Cancel" }).click();

  await expect(row.getByRole("button", { name: "Paid" })).toHaveCount(0);
  await row.getByRole("button", { name: "Confirm transfer already made" }).click();
  const confirm = page.getByRole("dialog");
  await confirm.getByLabel("Bank reference").fill("BCEL-FT-003");
  await confirm.getByLabel(/^Reason/).fill("transfer left before the ban, bank statement");
  await confirm.getByRole("button", { name: "Confirm transfer already made" }).click();
  await expect(page.getByText("u_still_banned: transfer recorded.")).toBeVisible();
  expect(bodies).toEqual([
    { bank_reference: "BCEL-FT-003" },
    { bank_reference: "BCEL-FT-003", confirm_reason: "transfer left before the ban, bank statement" },
  ]);
});

test("holds: review due, the identity wait list, place and release", async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem("lang", "en"));
  const hold = {
    id: "5d84544c-6694-41ce-b626-98c1a062913d",
    user_id: "u_banned",
    kind: "ban_cheating",
    reason: null,
    event_id: "ev-ban-1",
    placed_by: "system",
    placed_at: "2026-08-01T03:00:00Z",
    ends_at: null,
    review_due_at: "2026-10-30T03:00:00Z",
    review_due: true,
    released_by: null,
    released_at: null,
    release_reason: null,
    outcome: null,
    request_id: null,
  };
  const sent = await stand(page, [
    [
      /\/api\/v1\/admin\/payouts\/holds$/,
      () => ({
        holds: [hold],
        waiting: {
          period_month: "2026-10",
          total_lak: 415_000,
          creators: [
            { user_id: "u_norow", owed_lak: 300_000, owed_since: "2026-10-01" },
            { user_id: "u_wait", owed_lak: 115_000, owed_since: "2026-10-01" },
          ],
        },
      }),
    ],
    [/\/api\/v1\/admin\/payouts\/holds\/[^/]+\/release$/, () => ({ ...hold, outcome: "cancelled" })],
  ]);
  await signIn(page, "e2e-pay-a", ["bp.read", "bp.payout"]);
  await expect(page.locator("#sidebar")).toBeVisible();
  await page.goto("/payouts/holds");
  await expect(page.getByText("Review due")).toBeVisible();
  await expect(page.getByText("Ban: cheating")).toBeVisible();
  await expect(page.getByText("2 creators, 415,000 LAK in all")).toBeVisible();

  await page.route(/\/api\/v1\/admin\/payouts\/holds$/, (r) =>
    r.request().method() === "POST"
      ? r.fulfill(ok({ ...hold, kind: "fraud_review", user_id: r.request().postDataJSON().user_id }, 201))
      : r.fallback(),
  );
  const placed = page.waitForRequest((r) => r.method() === "POST" && r.url().endsWith("/api/v1/admin/payouts/holds"));
  await page.getByRole("button", { name: "Place fraud hold" }).click();
  const place = page.getByRole("dialog");
  await place.getByLabel("Creator user id").fill("u_suspect");
  await place.getByLabel(/^Reason/).fill("fake views from one phone");
  await place.getByRole("button", { name: "Place fraud hold" }).click();
  expect((await placed).postDataJSON()).toEqual({ user_id: "u_suspect", reason: "fake views from one phone" });

  await page.getByRole("button", { name: "Release", exact: true }).click();
  const release = page.getByRole("dialog");
  await release.getByRole("button", { name: "Fraud confirmed by an approved deduction" }).click();
  await release.getByLabel(/^Reason/).fill("fraud confirmed by finance");
  await release.getByRole("button", { name: "Release", exact: true }).click();
  await expect(release.getByText("Enter the id of an approved fraud deduction of this creator.")).toBeVisible();
  await release.getByLabel("Approved fraud deduction (request id)").fill("c0179266-f408-49ab-b1b3-a911024a16b6");
  await release.getByRole("button", { name: "Release", exact: true }).click();
  await expect(page.getByText("Hold released.")).toBeVisible();
  expect(sent[`/api/v1/admin/payouts/holds/${hold.id}/release`]).toEqual({
    outcome: "cancelled",
    reason: "fraud confirmed by finance",
    request_id: "c0179266-f408-49ab-b1b3-a911024a16b6",
  });
});

test("the payout pages render in Lao without console errors", async ({ page }) => {
  const errors: string[] = [];
  page.on("console", (m) => {
    if (m.type() === "error") errors.push(m.text());
  });
  await page.addInitScript(() => localStorage.setItem("lang", "lo"));
  await stand(page, [
    [/\/api\/v1\/admin\/payouts\?limit=200$/, () => [batch()]],
    [new RegExp(`/api/v1/admin/payouts/${id}$`), () => batch()],
  ]);
  await signIn(page, "e2e-pay-lo", ["bp.read", "bp.payout"]);
  await page.locator("#sidebar").getByRole("link", { name: "ການຈ່າຍເງິນຄຣີເອເຕີ" }).click();
  await expect(page.getByRole("heading", { level: 2, name: "ສ້າງຊຸດການຈ່າຍ" })).toBeVisible();
  await page.getByRole("link", { name: "ເປີດ", exact: true }).click();
  await expect(page.getByRole("main").getByText("ລໍຖ້າຄົນທີສອງ")).toBeVisible();
  await page.goto("/payouts/holds");
  await expect(page.getByRole("heading", { level: 2, name: "ລໍຖ້າການກວດສອບຕົວຕົນ" })).toBeVisible();
  expect(errors).toEqual([]);
});
