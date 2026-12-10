import { expect, test } from "@playwright/test";
import { signIn } from "./fixtures/login";

// Intent 0044: the Founding Creators page reads intent 0041's list (real cmd/admin, as points_admin)
// with basis=founding and the guarantee summary; identity's invite page is not configured, so
// Invite is disabled.
for (const lang of ["en", "lo"] as const) {
  test(`founding creators page renders from the staff API without console errors (${lang})`, async ({ page }) => {
    const errors: string[] = [];
    page.on("console", (m) => {
      if (m.type() === "error") errors.push(m.text());
    });
    await page.addInitScript((l) => localStorage.setItem("lang", l), lang);
    await signIn(page, `e2e-founding-${lang}`, ["bp.read"]);
    await expect(page.locator("#sidebar")).toBeVisible();
    const list = page.waitForResponse((r) => r.url().includes("/api/v1/admin/creators?") && r.status() === 200);
    const summary = page.waitForResponse((r) => r.url().endsWith("/api/v1/admin/guarantee/creators"));
    const name = lang === "en" ? "Founding Creators" : "ຄຣີເອເຕີຜູ້ບຸກເບີກ";
    await page.locator("#sidebar").getByRole("link", { name }).click();
    expect(new URL((await list).url()).searchParams.get("basis")).toBe("founding");
    expect((await summary).status()).toBe(200);
    const main = page.getByRole("main");
    await expect(main.getByRole("heading", { level: 1, name })).toBeVisible();
    await expect(main.getByText(lang === "en" ? /^\d+ of 10$/ : /^\d+ ຈາກ 10$/)).toBeVisible();
    await expect(
      main.getByText(
        lang === "en"
          ? /^Approved top-ups ever: \d+ of 10 creators, [\d,]+ LAK$/
          : /^ເງິນເຕີມທີ່ອະນຸມັດທັງໝົດ: \d+ ຈາກ 10 ຄຣີເອເຕີ, [\d,]+ LAK$/,
      ),
    ).toBeVisible();
    await expect(main.getByRole("button", { name: lang === "en" ? "Invite" : "ເຊີນ" })).toBeDisabled();
    await expect(main.getByRole("link", { name: lang === "en" ? "Invite" : "ເຊີນ" })).toHaveCount(0);
    expect(errors).toEqual([]);
  });
}

// Req. 3's columns next to the list, with the list and the summary stood in for.
test("each Founding Creator's guarantee months, outcomes (linking to the month) and approved top-ups", async ({ page }) => {
  const creator = {
    user_id: "u_e2e_founding",
    version: 3,
    today: { date: "2027-03-10", eligible: true, basis: "founding", reason: "" },
    payout_ready: true,
    payout_ready_first_at: "2026-12-20T03:00:00Z",
    founding_from: "2026-12-17",
    founding_until: "2027-12-16",
    target: null,
    updated_at: "2026-12-20T03:00:01Z",
  };
  const months = ["2027-01", "2027-02", "2027-03", "2027-04", "2027-05", "2027-06"];
  const ok = (data: unknown) => ({ status: 200, contentType: "application/json", body: JSON.stringify({ success: true, data }) });
  await page.route(/\/api\/v1\/admin\/creators\?/, (r) => r.fulfill(ok([creator])));
  await page.route(/\/api\/v1\/admin\/guarantee\/creators$/, (r) =>
    r.fulfill(
      ok({
        creators: [
          {
            user_id: "u_e2e_founding",
            founding_from: "2026-12-17",
            founding_until: "2027-12-16",
            guarantee_months: months,
            months: months.map((month, i) => ({
              month,
              outcome: i === 0 ? "approved" : i === 1 ? "excluded" : null,
              topup_lak: i < 2 ? 40_000 : null,
            })),
            approved_count: 1,
          },
        ],
        approved_creators: 1,
        max_creators: 10,
        approved_lak: 40_000,
      }),
    ),
  );
  await page.addInitScript(() => localStorage.setItem("lang", "en"));
  await signIn(page, "e2e-founding-cols", ["bp.read"]);
  await expect(page.locator("#sidebar")).toBeVisible();
  await page.locator("#sidebar").getByRole("link", { name: "Founding Creators" }).click();
  const main = page.getByRole("main");
  await expect(main.getByText("Approved top-ups ever: 1 of 10 creators, 40,000 LAK", { exact: true })).toBeVisible();
  for (const header of ["Guarantee months", "Guarantee outcomes", "Approved top-ups"]) {
    await expect(main.getByRole("columnheader", { name: header, exact: true })).toBeVisible();
  }
  const row = main.getByRole("row", { name: /u_e2e_founding/ });
  await expect(row.getByText("2027-01 – 2027-06", { exact: true })).toBeVisible();
  await expect(row.getByText("Approved", { exact: true })).toBeVisible();
  await expect(row.getByText("Excluded", { exact: true })).toBeVisible();
  await expect(row.getByRole("listitem").filter({ hasText: "2027-03" }).getByText("Not computed", { exact: true })).toBeVisible();
  await expect(row.getByRole("cell", { name: "1", exact: true })).toBeVisible();
  await row.getByRole("link", { name: "2027-02", exact: true }).click();
  await expect(page).toHaveURL(/\/guarantee\?month=2027-02$/);
});
