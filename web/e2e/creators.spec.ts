import { expect, test } from "@playwright/test";
import { signIn } from "./fixtures/login";

// Intent 0041: the creators list (real cmd/admin, as points_admin) and a creator page.
const target = { month: "2026-12", met: true, followers: 240, followers_target: 100, views_30d: 3150, views_target: 1500 };
const founding = {
  user_id: "u_e2e_founding",
  version: 3,
  today: { date: "2027-01-10", eligible: true, basis: "founding", reason: "" },
  payout_ready: true,
  payout_ready_first_at: "2026-12-20T03:00:00Z",
  founding_from: "2026-12-17",
  founding_until: "2027-12-16",
  target: null,
  updated_at: "2026-12-20T03:00:01Z",
};
const met = {
  ...founding,
  user_id: "u_e2e_target",
  today: { date: "2027-01-10", eligible: true, basis: "target", reason: "" },
  payout_ready: false,
  payout_ready_first_at: null,
  founding_from: null,
  founding_until: null,
  target,
};
const ok = (data: unknown) => ({ status: 200, contentType: "application/json", body: JSON.stringify({ success: true, data }) });

for (const lang of ["en", "lo"] as const) {
  test(`creators list renders from the staff API without console errors (${lang})`, async ({ page }) => {
    const errors: string[] = [];
    page.on("console", (m) => {
      if (m.type() === "error") errors.push(m.text());
    });
    await page.addInitScript((l) => localStorage.setItem("lang", l), lang);
    await signIn(page, `e2e-creators-${lang}`, ["bp.read"]);
    await expect(page.locator("#sidebar")).toBeVisible();
    const list = page.waitForResponse((r) => r.url().includes("/api/v1/admin/creators?") && r.status() === 200);
    await page
      .locator("#sidebar")
      .getByRole("link", { name: lang === "en" ? "Creators" : "ຄຣີເອເຕີ", exact: true })
      .click();
    await list;
    await expect(page.getByRole("heading", { level: 1, name: lang === "en" ? /^Creators$/ : /^ຄຣີເອເຕີ$/ })).toBeVisible();
    expect(errors).toEqual([]);
  });
}

test("creators filters, list and creator page show today's basis, the window, the target and the history", async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem("lang", "en"));
  const asked: string[] = [];
  await page.route(/\/api\/v1\/admin\/creators\?/, (r) => {
    const q = new URL(r.request().url()).searchParams;
    asked.push(q.toString());
    return r.fulfill(ok(q.get("basis") === "target" ? [met] : [founding, met]));
  });
  await page.route(/\/api\/v1\/admin\/creators\/u_e2e_target$/, (r) =>
    r.fulfill(
      ok({
        ...met,
        history: [
          {
            version: 3,
            effective_on: "2027-01-01",
            occurred_at: "2026-12-31T17:20:00Z",
            received_at: "2026-12-31T17:20:02Z",
            event_id: "evt-e2e-3",
            payout_ready: false,
            founding_from: null,
            founding_until: null,
            target,
          },
        ],
      }),
    ),
  );
  await signIn(page, "e2e-creators", ["bp.read"]);
  await expect(page.getByRole("heading", { name: "Overview" })).toBeVisible();
  await page.goto("/creators");
  const table = page.getByRole("table", { name: "Creators" });
  await expect(table.getByRole("row").filter({ hasText: "u_e2e_founding" }).getByText("Founding Creator")).toBeVisible();
  await expect(table.getByText("2026-12-17 – 2027-12-16")).toBeVisible();
  await expect(table.getByText("followers 240 / 100, views 3,150 / 1,500")).toBeVisible();

  await page.getByRole("button", { name: "Target met" }).click();
  await page.waitForURL("**/creators?basis=target");
  await expect(table.getByText("u_e2e_founding")).toHaveCount(0);
  expect(asked.at(-1)).toContain("basis=target");

  await table.getByRole("link", { name: "u_e2e_target" }).click();
  await page.waitForURL("**/creators/u_e2e_target");
  await expect(page.getByText("Earns today (2027-01-10)")).toBeVisible();
  await expect(page.getByText("Not a Founding Creator")).toBeVisible();
  await expect(page.getByText("Not ready", { exact: true }).first()).toBeVisible();
  const history = page.getByRole("table", { name: "History" });
  await expect(history.getByText("evt-e2e-3")).toBeVisible();
  await expect(history.getByText("2027-01-01")).toBeVisible();
});
