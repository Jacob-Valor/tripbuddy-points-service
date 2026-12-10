import { expect, test } from "@playwright/test";
import { signIn } from "./fixtures/login";

// Intent 0042: the creator cash section of the creators page (real cmd/admin, as points_admin), a
// closed month and one creator's month on the creator page.
const ok = (data: unknown) => ({ status: 200, contentType: "application/json", body: JSON.stringify({ success: true, data }) });
const close = {
  month: "2026-10",
  budget_lak: 1_000_000,
  cap_lak: 2_000_000,
  reel_rate_lak: "5.0000",
  reel_floor_lak: "3.0000",
  photo_rate_lak: "1.2500",
  photo_floor_lak: "0.7500",
  floor_ratio_num: 3,
  floor_ratio_den: 5,
  factor_num: 3,
  factor_den: 5,
  full_lak: 3_100_000,
  capped_lak: 2_600_000,
  cut_lak: 1_560_000,
  held_lak: 559_999,
  final_lak: 999_999,
  started_at: "2026-11-14T19:00:00Z",
  finished_at: "2026-11-14T19:00:01Z",
};
const line = {
  user_id: "u_e2e_cash",
  full_lak: 2_500_000,
  capped_lak: 2_000_000,
  cut_lak: 1_200_000,
  held_lak: 430_770,
  final_lak: 769_230,
  estimate_lak: 2_500_000,
  month_close_lak: -1_730_770,
  month_close_entry_id: 42,
};
const hold = {
  id: 7,
  month: "2026-10",
  user_id: "u_e2e_cash",
  amount_lak: 430_770,
  state: "open",
  created_at: "2026-11-14T19:00:01Z",
};

for (const lang of ["en", "lo"] as const) {
  test(`creator cash section renders from the staff API without console errors (${lang})`, async ({ page }) => {
    const errors: string[] = [];
    page.on("console", (m) => {
      if (m.type() === "error") errors.push(m.text());
    });
    await page.addInitScript((l) => localStorage.setItem("lang", l), lang);
    await signIn(page, `e2e-creator-cash-${lang}`, ["bp.read", "bp.report"]);
    await expect(page.locator("#sidebar")).toBeVisible();
    const closes = page.waitForResponse((r) => r.url().endsWith("/api/v1/admin/creator-cash/closes") && r.status() === 200);
    const holds = page.waitForResponse(
      (r) => r.url().includes("/api/v1/admin/creator-cash/holds?state=open") && r.status() === 200,
    );
    await page
      .locator("#sidebar")
      .getByRole("link", { name: lang === "en" ? "Creators" : "ຄຣີເອເຕີ", exact: true })
      .click();
    await Promise.all([closes, holds]);
    await expect(page.getByRole("heading", { level: 2, name: lang === "en" ? /^Creator cash$/ : /^ເງິນຄຣີເອເຕີ$/ })).toBeVisible();
    expect(errors).toEqual([]);
  });
}

test("a reader without bp.report sees no creator cash closes", async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem("lang", "en"));
  await page.route(/\/api\/v1\/admin\/creators\?/, (r) => r.fulfill(ok([])));
  await signIn(page, "e2e-creator-cash-reader", ["bp.read"]);
  await expect(page.getByRole("heading", { name: "Overview" })).toBeVisible();
  await page.goto("/creators");
  await expect(page.getByRole("heading", { level: 1, name: "Creators" })).toBeVisible();
  await expect(page.getByRole("heading", { name: "Creator cash" })).toHaveCount(0);
});

test("closed month, its lines, the holds and a creator's days", async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem("lang", "en"));
  await page.route(/\/api\/v1\/admin\/creators\?/, (r) => r.fulfill(ok([])));
  await page.route(/\/api\/v1\/admin\/creator-cash\/closes$/, (r) => r.fulfill(ok([close])));
  await page.route(/\/api\/v1\/admin\/creator-cash\/closes\/2026-10$/, (r) => r.fulfill(ok({ ...close, lines: [line] })));
  await page.route(/\/api\/v1\/admin\/creator-cash\/holds\?/, (r) => r.fulfill(ok([hold])));
  await page.route(/\/api\/v1\/admin\/creators\/u_e2e_cash$/, (r) =>
    r.fulfill(
      ok({
        user_id: "u_e2e_cash",
        version: 1,
        today: { date: "2026-11-20", eligible: true, basis: "target", reason: "" },
        payout_ready: false,
        payout_ready_first_at: null,
        founding_from: null,
        founding_until: null,
        target: null,
        updated_at: "2026-10-01T03:00:00Z",
        history: [],
      }),
    ),
  );
  const asked: string[] = [];
  await page.route(/\/api\/v1\/admin\/creator-cash\/creators\/u_e2e_cash\?/, (r) => {
    asked.push(new URL(r.request().url()).searchParams.get("month") ?? "");
    return r.fulfill(
      ok({
        user_id: "u_e2e_cash",
        month: "2026-10",
        closed: true,
        days: [
          {
            post_id: "p_e2e",
            earn_day: "2026-10-03",
            metric: "reel_views_40s",
            quantity: 500_000,
            revision: 2,
            outcome: "counted",
            amount_lak: 2_500_000,
          },
        ],
        estimate_lak: 2_500_000,
        estimate_capped_lak: 2_000_000,
        full_lak: 2_500_000,
        final_lak: 769_230,
        held_lak: 430_770,
        over_cap_lak: 500_000,
        holds: [hold],
      }),
    );
  });
  await signIn(page, "e2e-creator-cash", ["bp.read", "bp.report"]);
  await expect(page.getByRole("heading", { name: "Overview" })).toBeVisible();
  await page.goto("/creators");
  const closes = page.getByRole("table", { name: "Closed months" });
  await expect(closes.getByText("60%")).toBeVisible();
  await expect(page.getByRole("table", { name: "Open holds" }).getByText("430,770 LAK")).toBeVisible();

  await closes.getByRole("button", { name: "2026-10" }).click();
  await expect(page.getByText("60% (3/5)")).toBeVisible();
  const lines = page.getByRole("table", { name: "Creators" });
  await expect(lines.getByText("−1,730,770 LAK").or(lines.getByText("-1,730,770 LAK"))).toBeVisible();

  await lines.getByRole("link", { name: "u_e2e_cash" }).click();
  await page.waitForURL("**/creators/u_e2e_cash");
  await page.getByLabel("Month", { exact: true }).fill("2026-10");
  const days = page.getByRole("table", { name: "Days" });
  await expect(days.getByText("Counted")).toBeVisible();
  await expect(page.getByText("769,230 LAK")).toBeVisible();
  expect(asked.at(-1)).toBe("2026-10");
});
