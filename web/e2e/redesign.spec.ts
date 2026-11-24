import { expect, test } from "@playwright/test";
import { signIn } from "./fixtures/login";

test.beforeEach(async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem("lang", "en"));
});

test("theme can be changed from the account menu with the keyboard alone", async ({ page }) => {
  await signIn(page, "e2e-keys", ["bp.read"]);
  await expect(page.getByRole("heading", { name: "Overview" })).toBeVisible();
  await page.getByRole("button", { name: "Account and settings" }).focus();
  await page.keyboard.press("Enter");
  await expect(page.getByRole("menuitem", { name: "Profile" })).toBeFocused();
  // Radix moves focus a tick after each arrow key; a key pressed before that lands on the old item,
  // so each step waits for the focus to arrive.
  for (const name of ["System", "Light", "Dark"]) {
    await page.keyboard.press("ArrowDown");
    await expect(page.getByRole("menuitemradio", { name })).toBeFocused();
  }
  await page.keyboard.press("Enter");
  await expect(page.locator("html")).toHaveAttribute("data-theme", "dark");
});

test("moving from one wallet to another starts the new adjustment for the new user", async ({ page }) => {
  const a = `u_e2e_a${Date.now()}`;
  const b = `u_e2e_b${Date.now()}`;
  await signIn(page, "e2e-wallets", ["bp.read", "bp.adjust"]);
  await expect(page.getByRole("heading", { name: "Overview" })).toBeVisible();
  await page.goto(`/wallets/${a}`);
  await page.getByRole("button", { name: "New adjustment" }).click();
  await expect(page.getByRole("dialog").getByLabel("User id")).toHaveValue(a);
  await page.getByRole("dialog").getByRole("button", { name: "Cancel" }).click();

  await page.keyboard.press("Control+k");
  await page.getByRole("combobox").fill(b);
  await page.keyboard.press("Enter");
  await page.waitForURL(`**/wallets/${b}`);
  await page.getByRole("button", { name: "New adjustment" }).click();
  await expect(page.getByRole("dialog").getByLabel("User id")).toHaveValue(b);
});

test("a finance session without bp.read gets no alerts bell and no wallet jump", async ({ page }) => {
  await signIn(page, "e2e-finance-only", ["bp.report"]);
  await expect(page.getByRole("link", { name: "Monthly report" })).toBeVisible();
  await expect(page.getByRole("link", { name: /^Alerts/ })).toHaveCount(0);
  await page.keyboard.press("Control+k");
  await page.getByRole("combobox").fill("u_somebody_1");
  await expect(page.getByRole("option", { name: /Open wallet/ })).toHaveCount(0);
});

test("the password can be shown and hidden again without losing what was typed", async ({ page }) => {
  await page.goto("/login");
  const field = page.getByLabel("Password", { exact: true });
  await field.fill("dev-password");
  await expect(field).toHaveAttribute("type", "password");
  await page.getByRole("button", { name: "Show password" }).click();
  await expect(field).toHaveAttribute("type", "text");
  await expect(field).toHaveValue("dev-password");
  await expect(page.getByRole("button", { name: "Hide password" })).toHaveAttribute("aria-pressed", "true");
  await page.getByRole("button", { name: "Hide password" }).click();
  await expect(field).toHaveAttribute("type", "password");
});
