import { expect, test } from "@playwright/test";
import { signIn } from "./fixtures/login";

test.beforeEach(async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem("lang", "en"));
});

test("alerts page lists the monitor's alerts or says there are none", async ({ page }) => {
  await signIn(page, "e2e-alerts", ["bp.read"]);
  await expect(page.getByRole("heading", { name: "Overview" })).toBeVisible();
  await page.goto("/alerts");
  await expect(page.getByRole("heading", { name: "Alerts", exact: true })).toBeVisible();
  const table = page.getByRole("table", { name: "Alerts" });
  await expect(table).toBeVisible();
  // The compose monitor may or may not have opened one: either rows with a state, or the empty line.
  await expect(table.getByText(/^(Open|Resolved|Nothing here yet\.)$/).first()).toBeVisible();
});

test("profile shows the signed-in subject and the permissions from the token", async ({ page }) => {
  await signIn(page, "e2e-profile", ["bp.read", "bp.adjust"]);
  await expect(page.getByRole("heading", { name: "Overview" })).toBeVisible();
  await page.goto("/profile");
  await expect(page.getByRole("heading", { name: "Profile" })).toBeVisible();
  const main = page.locator("#main");
  await expect(main.getByText("e2e-profile", { exact: true })).toBeVisible();
  await expect(main.getByText("bp.adjust", { exact: true })).toBeVisible();
  await expect(main.getByText("Ask for point adjustments")).toBeVisible();
  await expect(main.getByText("bp.approve", { exact: true })).toHaveCount(0);
});

test("wallet search opens the wallet of the user id typed", async ({ page }) => {
  const id = `u_e2e_search${Date.now()}`;
  await signIn(page, "e2e-search", ["bp.read"]);
  await expect(page.getByRole("heading", { name: "Overview" })).toBeVisible();
  await page.goto("/wallets");
  await page.getByLabel("User id").fill(`  ${id}  `);
  await page.getByRole("button", { name: "Open wallet" }).click();
  await page.waitForURL(`**/wallets/${id}`);
  await expect(page.getByText("No points yet")).toBeVisible();
});

test("a refused sign-in shows the error and stays on the login page", async ({ page }) => {
  await page.route("**/api/v1/auth/login", (r) =>
    r.fulfill({
      status: 401,
      contentType: "application/json",
      body: JSON.stringify({ success: false, error: { code: "INVALID_CREDENTIALS", message: "Wrong email or password" } }),
    }),
  );
  let exchanged = false;
  await page.route("**/api/v1/auth/staff-token", (r) => {
    exchanged = true;
    return r.abort();
  });
  await page.goto("/login");
  await page.getByLabel("Email").fill("e2e-wrong@tripbuddy.la");
  await page.getByLabel(/^Password$/).fill("not-the-password");
  await page.getByRole("button", { name: "Sign in" }).click();
  await expect(page.getByRole("alert")).toHaveText("Sign-in failed: Wrong email or password");
  await expect(page).toHaveURL(/\/login/);
  await expect(page.getByRole("button", { name: "Sign in" })).toBeEnabled();
  expect(exchanged).toBe(false);
});
