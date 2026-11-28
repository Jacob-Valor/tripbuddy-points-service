import { expect, test } from "@playwright/test";
import { signIn } from "./fixtures/login";

test.beforeEach(async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem("lang", "en"));
});

test("sign in, see the overview, turn a kill switch off and on with a reason", async ({ page }) => {
  await signIn(page, "e2e-staff", ["bp.read", "bp.kill_switch"]);
  await expect(page.getByRole("heading", { name: "Overview" })).toBeVisible();
  await expect(page.getByText("Kill switches that are off")).toBeVisible();

  await page.getByRole("link", { name: "Kill switches", exact: true }).click();
  const key = `game.sponsor.e2e${Date.now()}`;
  await page.getByRole("button", { name: "Switch off another key" }).click();
  await page.getByRole("dialog").getByLabel("Switch key (for example earn.rule.post)").fill(key);

  const dialog = page.getByRole("dialog");
  await dialog.getByRole("button", { name: "Turn off" }).click();
  await expect(dialog.getByText("Reason (at least 5 characters)").last()).toBeVisible(); // too short: refused before sending
  await dialog.getByLabel("Reason (at least 5 characters)").fill("e2e abuse wave");
  await dialog.getByRole("button", { name: "Turn off" }).click();
  await expect(dialog).toBeHidden();

  const row = page.getByRole("row", { name: new RegExp(key) });
  await expect(row.getByText("Off", { exact: true })).toBeVisible();
  await expect(row.getByText("e2e-staff")).toBeVisible();

  await row.getByRole("switch").click();
  await page.getByRole("dialog").getByLabel("Reason (at least 5 characters)").fill("e2e wave over");
  await page.getByRole("dialog").getByRole("button", { name: "Turn on" }).click();
  await expect(row.getByText("On", { exact: true })).toBeVisible();
});

test("a reader sees the switches but no buttons to change them", async ({ page }) => {
  await signIn(page, "e2e-reader", ["bp.read"]);
  await page.getByRole("link", { name: "Kill switches", exact: true }).click();
  await expect(page.getByRole("table", { name: "Kill switches" })).toBeVisible();
  await expect(page.getByRole("switch")).toHaveCount(0);
  await expect(page.getByRole("button", { name: "Switch off another key" })).toHaveCount(0);
});
