import { expect, test } from "@playwright/test";
import { signIn } from "./fixtures/login";

test.beforeEach(async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem("lang", "en"));
});

test("a bp.report person opens the farming report; the stack has no redeemed vouchers", async ({ page }) => {
  await signIn(page, "e2e-farming", ["bp.report"]);
  const nav = page.locator("#sidebar");
  await nav.getByRole("link", { name: "Farming report" }).click();
  await expect(page.getByRole("heading", { level: 1, name: /^Farming report$/ })).toBeVisible();
  await expect(page.getByText("Nobody matches this week.")).toBeVisible();
});

test("a Monday that has not started in Laos is refused", async ({ page }) => {
  await signIn(page, "e2e-farming-next", ["bp.report"]);
  await expect(page.locator("#sidebar").getByRole("link", { name: "Farming report" })).toBeVisible();
  const lao = new Date(Date.now() + 7 * 3_600_000);
  const next = new Date(Date.UTC(lao.getUTCFullYear(), lao.getUTCMonth(), lao.getUTCDate() + ((8 - lao.getUTCDay()) % 7 || 7)));
  await page.goto(`/farming?week=${next.toISOString().slice(0, 10)}`);
  await expect(page.getByRole("alert")).toContainText("WEEK_NOT_STARTED");
});
