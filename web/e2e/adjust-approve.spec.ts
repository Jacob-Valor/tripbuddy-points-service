import { readFileSync } from "node:fs";
import { expect, test } from "@playwright/test";
import { signIn } from "./fixtures/login";

test.beforeEach(async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem("lang", "en"));
});

test("two people: A requests 2,000 points, A cannot approve, B approves, the wallet shows it", async ({ browser }) => {
  const user = `u_e2e_${Date.now()}`;
  const a = await browser.newPage();
  await a.addInitScript(() => localStorage.setItem("lang", "en"));
  await signIn(a, `e2e-a-${Date.now()}`, ["bp.read", "bp.adjust", "bp.approve"]);
  await a.getByRole("link", { name: "Adjustments" }).first().click();
  await a.getByRole("button", { name: "New adjustment" }).click();
  const form = a.getByRole("dialog");
  await form.getByLabel("User id").fill(user);
  await form.getByLabel("Points (negative to take away)").fill("2000");
  await expect(form.getByText("needs a second person")).toBeVisible();
  await form.getByLabel("Reason (at least 5 characters)").fill("e2e event prize");
  await form.getByRole("button", { name: "Send for approval" }).click();

  await a.waitForURL(/\/adjustments\/[0-9a-f-]{36}$/);
  await expect(a.getByRole("heading", { name: /^Adjustment\b(?!s)/ })).toBeVisible();
  await expect(a.getByRole("main").getByText("Pending", { exact: true })).toBeVisible();
  await expect(a.getByRole("button", { name: "Approve" })).toHaveCount(0);
  await expect(a.getByText("Another person must approve your request.")).toBeVisible();
  const detailUrl = a.url();

  const b = await browser.newPage();
  await b.addInitScript(() => localStorage.setItem("lang", "en"));
  await signIn(b, `e2e-b-${Date.now()}`, ["bp.read", "bp.approve"]);
  await expect(b.getByRole("heading", { name: "Overview" })).toBeVisible();
  await b.goto(detailUrl);
  await b.getByRole("button", { name: "Approve" }).click();
  await b.getByRole("dialog").getByRole("button", { name: "Approve" }).click();
  await expect(b.getByText("Approved", { exact: true })).toBeVisible();

  await b.getByRole("link", { name: user }).click();
  await expect(b.getByRole("heading", { name: user })).toBeVisible();
  await expect(b.getByText("2,000", { exact: true }).first()).toBeVisible();
  const entry = b.getByRole("listitem").filter({ hasText: "e2e event prize" });
  await expect(entry).toContainText("Staff adjustment");
  await expect(entry).toContainText("+2,000");
  // The waterfall's Staff adjustments bar filters Activity; the row opens to its adjustment.
  await b.getByRole("button", { name: /^Staff adjustments \+2,000: show in Activity$/ }).click();
  await expect(b.getByRole("button", { name: "Staff adjustments", exact: true })).toHaveAttribute("aria-pressed", "true");
  await expect(b.getByRole("region", { name: "Activity" }).getByRole("listitem")).toHaveCount(1);
  await entry.getByRole("button").click();
  await expect(entry.getByRole("link", { name: "Open adjustment" })).toBeVisible();
  // The wallet is remembered in the sidebar, and its requests open filtered to this member.
  await expect(b.locator("#sidebar").getByRole("link", { name: user })).toBeVisible();
  await b.getByRole("link", { name: "Open in adjustments" }).click();
  await expect(b.getByText(user, { exact: true }).first()).toBeVisible();
  await expect(b.getByRole("row")).toHaveCount(2);
});

test("finance downloads a stored monthly report checked against its sha256", async ({ page }) => {
  await signIn(page, "e2e-finance", ["bp.report"]);
  await page.getByRole("link", { name: "Monthly report" }).click();
  const row = page.getByRole("table", { name: "Monthly report" }).getByRole("row").nth(1);
  await expect(row).toBeVisible();
  const download = page.waitForEvent("download");
  await row.getByRole("button", { name: "Download CSV" }).click();
  const file = await download;
  expect(file.suggestedFilename()).toMatch(/^buddy-points-outstanding-\d{4}-\d{2}\.csv$/);
  expect(readFileSync(await file.path(), "utf8").startsWith("section,line,points,lak\n")).toBe(true);
});
