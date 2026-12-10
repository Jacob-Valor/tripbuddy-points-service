import { expect, test } from "@playwright/test";
import { signIn } from "./fixtures/login";

test.beforeEach(async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem("lang", "en"));
});

const ok = (data: unknown) => ({ status: 200, contentType: "application/json", body: JSON.stringify({ success: true, data }) });

// The vendor's staff and rewards page sits at /vendors/$vendorId/staff, next to (not on top of) its
// payable statement at /vendors/$vendorId; each links to the other.
test("vendor staff page lists the staff and links to the vendor's statement", async ({ page }) => {
  await page.route(/\/api\/v1\/admin\/vendors\/v_e2e\/staff(\?|$)/, (r) =>
    r.fulfill(ok([{ vendor_id: "v_e2e", user_id: "u_staff_e2e", active: true, updated_at: "2026-12-01T03:00:00Z", version: 2 }])),
  );
  await page.route(/\/api\/v1\/admin\/rewards(\?|$)/, (r) => r.fulfill(ok({ rewards: [] })));
  await signIn(page, "e2e-vendor-staff", ["bp.read"]);
  await expect(page.getByRole("heading", { name: "Overview" })).toBeVisible();
  await page.goto("/vendors/v_e2e/staff");
  await expect(page.getByRole("heading", { name: "Vendor v_e2e" })).toBeVisible();
  await expect(page.getByRole("table", { name: "Staff list" }).getByText("u_staff_e2e")).toBeVisible();
  await page.getByRole("link", { name: "Payable statement of this vendor" }).click();
  await expect(page).toHaveURL(/\/vendors\/v_e2e(\?|$)/);
  await page.getByRole("link", { name: "Staff and rewards of this vendor" }).click();
  await expect(page).toHaveURL(/\/vendors\/v_e2e\/staff$/);
});
