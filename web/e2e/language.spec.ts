import { expect, test } from "@playwright/test";
import { signIn } from "./fixtures/login";

// Each language is its own chunk (src/lib/i18n.tsx): Lao is in place on first paint, English loads on switch.
test("Lao by default, English once chosen from the account menu", async ({ page }) => {
  await signIn(page, "e2e-lang", ["bp.read"]);
  await expect(page.getByRole("heading", { name: "ພາບລວມ" })).toBeVisible();
  await page.getByRole("button", { name: "ບັນຊີ ແລະ ການຕັ້ງຄ່າ" }).click();
  await page.getByRole("menuitemradio", { name: "English" }).click();
  // The menu stays open after a choice; it relabels itself once the English dictionary is in.
  await expect(page.getByRole("menu", { name: "Account and settings" })).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(page.getByRole("heading", { name: "Overview" })).toBeVisible();
  await expect(page.locator("html")).toHaveAttribute("lang", "en");
  await page.getByRole("button", { name: "Account and settings" }).click();
  await page.getByRole("menuitemradio", { name: "ລາວ" }).click();
  await expect(page.getByRole("menu", { name: "ບັນຊີ ແລະ ການຕັ້ງຄ່າ" })).toBeVisible();
  await page.keyboard.press("Escape");
  await expect(page.getByRole("heading", { name: "ພາບລວມ" })).toBeVisible();
});
