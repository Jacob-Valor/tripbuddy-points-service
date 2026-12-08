import { expect, test } from "@playwright/test";
import { signIn } from "./fixtures/login";

test.beforeEach(async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem("lang", "en"));
});

test("a bp.report-only person sees only Sponsor statements in Funds; an unknown sponsor's month adds up to 0", async ({
  page,
}) => {
  await signIn(page, "e2e-statement", ["bp.report"]);
  const nav = page.locator("#sidebar");
  await expect(nav.getByRole("link", { name: "Sponsor statements" })).toBeVisible();
  for (const name of ["Issue log", "Accounts", "Campaigns"]) await expect(nav.getByRole("link", { name })).toHaveCount(0);
  await nav.getByRole("link", { name: "Sponsor statements" }).click();
  await page.getByLabel("Sponsor id").fill(`e2e_none_${Date.now()}`);
  await page.getByRole("button", { name: "Show statement" }).click();
  const card = page.getByRole("table", { name: "Sponsor statements" });
  await expect(card.getByRole("row")).toHaveCount(7);
  await expect(card.getByText("0", { exact: true })).toHaveCount(7);
  await expect(page.getByText(/^Adds up:/)).toBeVisible();
});

test("the current month is refused as not finished", async ({ page }) => {
  await signIn(page, "e2e-statement-now", ["bp.report"]);
  await expect(page.locator("#sidebar").getByRole("link", { name: "Sponsor statements" })).toBeVisible();
  const lao = new Date(Date.now() + 7 * 3_600_000).toISOString().slice(0, 7);
  await page.goto(`/statements?sponsor=e2e_now&month=${lao}`);
  await expect(page.getByRole("alert")).toContainText("MONTH_NOT_FINISHED");
});
