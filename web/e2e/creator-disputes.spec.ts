import { expect, test } from "@playwright/test";
import { signIn } from "./fixtures/login";

// Intent 0045: the disputes section of the creators page (real cmd/admin, as points_admin), then one
// dispute and a hold release with the staff API mocked.
const ok = (data: unknown) => ({ status: 200, contentType: "application/json", body: JSON.stringify({ success: true, data }) });
const dispute = {
  id: "0b7d1c4e-0000-4000-8000-000000000045",
  user_id: "u_e2e_disp",
  period_month: "2026-10",
  channel: "whatsapp",
  received_at: "2026-11-18T02:00:00Z",
  summary: "My views of 3 October are missing",
  claimed_lak: 250_000,
  opened_by: "staff-a",
  opened_at: "2026-11-18T03:00:00Z",
  status: "open",
  late: false,
  first_answer_due: "2026-11-19T11:00:00Z",
  resolve_due: "2026-11-24T17:00:00Z",
  overdue: true,
};

for (const lang of ["en", "lo"] as const) {
  test(`creator disputes page renders from the staff API without console errors (${lang})`, async ({ page }) => {
    const errors: string[] = [];
    page.on("console", (m) => {
      if (m.type() === "error") errors.push(m.text());
    });
    await page.addInitScript((l) => localStorage.setItem("lang", l), lang);
    await signIn(page, `e2e-disputes-${lang}`, ["bp.read", "bp.adjust"]);
    await expect(page.locator("#sidebar")).toBeVisible();
    const list = page.waitForResponse((r) => r.url().includes("/api/v1/admin/creator-disputes?") && r.status() === 200);
    await page
      .locator("#sidebar")
      .getByRole("link", { name: lang === "en" ? "Creators" : "ຄຣີເອເຕີ", exact: true })
      .click();
    await list;
    await expect(page.getByRole("heading", { level: 2, name: lang === "en" ? "Disputes" : "ຄຳຮ້ອງ" })).toBeVisible();
    await expect(page.getByRole("button", { name: lang === "en" ? "Record dispute" : "ບັນທຶກຄຳຮ້ອງ" })).toBeVisible();
    expect(errors).toEqual([]);
  });
}

test("a dispute's statement, a proposed correction and a hold release", async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem("lang", "en"));
  await page.route(/\/api\/v1\/admin\/creator-disputes\?/, (r) => r.fulfill(ok([dispute])));
  await page.route(/\/api\/v1\/admin\/creator-disputes\/[0-9a-f-]+$/, (r) =>
    r.fulfill(
      ok({
        ...dispute,
        statement: {
          estimate_lak: 2_500_000,
          month_close_lak: -1_730_770,
          final_lak: 769_230,
          guarantee_topup_lak: 0,
          corrections_lak: 0,
          owed_lak: 769_230,
        },
        audit: [{ actor: "staff-a", action: "creator_dispute.opened", reason: dispute.summary, at: dispute.opened_at }],
      }),
    ),
  );
  const posted: unknown[] = [];
  await page.route(/\/api\/v1\/admin\/adjustments$/, (r) => {
    posted.push(r.request().postDataJSON());
    return r.fulfill({
      status: 201,
      contentType: "application/json",
      body: JSON.stringify({ success: true, data: { id: "adj-1", status: "pending", target: "creator_cash" } }),
    });
  });
  await signIn(page, "e2e-disputes", ["bp.read", "bp.adjust", "bp.report"]);
  await expect(page.getByRole("heading", { name: "Overview" })).toBeVisible();
  await page.route(/\/api\/v1\/admin\/creators\?/, (r) => r.fulfill(ok([])));
  await page.route(/\/api\/v1\/admin\/creator-cash\/closes$/, (r) => r.fulfill(ok([])));
  await page.route(/\/api\/v1\/admin\/creator-cash\/holds\?/, (r) =>
    r.fulfill(
      ok([
        {
          id: 7,
          month: "2026-10",
          user_id: "u_e2e_disp",
          amount_lak: 430_770,
          state: "open",
          created_at: "2026-11-14T19:00:01Z",
        },
      ]),
    ),
  );
  await page.goto("/creators");
  const table = page.getByRole("table", { name: "Disputes" });
  await expect(table.getByText("Overdue")).toBeVisible();
  await table.getByRole("button", { name: "u_e2e_disp" }).click();
  await expect(page.getByText("769,230 LAK").first()).toBeVisible();
  await page.getByRole("button", { name: "Propose correction" }).click();
  await page.getByLabel("Correction in LAK (negative lowers what is owed)").fill("120,000");
  await page.getByRole("dialog").getByRole("textbox").last().fill("recounted the views of 3 October");
  await page.getByRole("dialog").getByRole("button", { name: "Propose correction" }).click();
  await expect.poll(() => posted.length).toBe(1);
  expect(posted[0]).toMatchObject({
    target: "creator_cash",
    creator_kind: "adjustment",
    amount: 120_000,
    dispute_id: dispute.id,
    user_id: "u_e2e_disp",
  });

  await page.getByRole("table", { name: "Open holds" }).getByRole("button", { name: "Release" }).click();
  await page.getByRole("dialog").getByRole("textbox").last().fill("budget allows it now");
  await page.getByRole("dialog").getByRole("button", { name: "Release" }).click();
  await expect.poll(() => posted.length).toBe(2);
  expect(posted[1]).toMatchObject({ target: "creator_cash", creator_kind: "hold_release", hold_id: 7, user_id: "u_e2e_disp" });
});
