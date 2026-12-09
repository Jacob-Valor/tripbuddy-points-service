import { expect, type Page, test } from "@playwright/test";
import { signIn, standInIdentity } from "./fixtures/login";

test.beforeEach(async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem("lang", "en"));
});

const refuse = (page: Page, path: string, status: number, code: string, details?: object) =>
  page.route(`**${path}`, (r) =>
    r.fulfill({
      status,
      contentType: "application/json",
      body: JSON.stringify({ success: false, error: { code, message: "identity's own words", details } }),
    }),
  );

async function password(page: Page, email = "e2e-staff@tripbuddy.la") {
  await page.goto("/login");
  await page.getByLabel("Email").fill(email);
  await page.getByLabel(/^Password$/).fill("dev-password");
  await page.getByRole("button", { name: "Sign in" }).click();
}

test("a wrong password stays on the password step with our words", async ({ page }) => {
  const calls = await standInIdentity(page, "e2e-wrong", ["bp.read"]);
  await refuse(page, "/api/v1/auth/login", 401, "INVALID_CREDENTIALS");
  await password(page);
  await expect(page.getByRole("alert")).toHaveText("Wrong email or password.");
  await expect(page).toHaveURL(/\/login/);
  await expect(page.getByRole("button", { name: "Sign in" })).toBeEnabled();
  expect(calls).toEqual([]);
});

test("a locked account says when to try again", async ({ page }) => {
  await refuse(page, "/api/v1/auth/login", 423, "ACCOUNT_LOCKED", { seconds_until_unlock: 840 });
  await password(page);
  await expect(page.getByRole("alert")).toHaveText("Too many wrong attempts: this account is locked. Try again in 14 min.");
});

test("an account without an authenticator is told to finish enrolment", async ({ page }) => {
  await page.route("**/api/v1/auth/login", (r) =>
    r.fulfill({
      status: 200,
      contentType: "application/json",
      body: JSON.stringify({ success: true, data: { mfa_required: true, challenge_id: "ch", enrolled: false, expires_in: 300 } }),
    }),
  );
  await password(page);
  await expect(page.getByRole("alert")).toHaveText(/Your authenticator is not set up yet/);
  await expect(page.getByLabel("Authenticator code")).toHaveCount(0);
});

test("a wrong code stays on the code step; a recovery code signs in; sign out ends the identity session", async ({ page }) => {
  const calls = await standInIdentity(page, "e2e-recovery", ["bp.read"]);
  await password(page, "e2e-recovery@tripbuddy.la");
  await page.getByLabel("Authenticator code").fill("000000");
  await page.getByRole("button", { name: "Verify" }).click();
  await expect(page.getByRole("alert")).toHaveText("That code is not right. Check your authenticator app and try again.");

  await page.getByRole("button", { name: "Use a recovery code instead" }).click();
  await page.getByLabel("Recovery code").fill("abcd-efgh-ijkl");
  await page.getByRole("button", { name: "Verify" }).click();
  await expect(page.getByRole("heading", { name: "Overview" })).toBeVisible();

  await page.getByRole("button", { name: "Account and settings" }).click();
  await page.getByRole("menuitem", { name: "Sign out" }).click();
  await expect(page).toHaveURL(/\/login/);
  await expect
    .poll(() => calls)
    .toEqual(["/api/v1/auth/login", "/api/v1/auth/mfa/totp/challenge", "/api/v1/auth/mfa/totp/challenge", "/api/v1/auth/logout"]);
});

test("an expired challenge goes back to the password step", async ({ page }) => {
  await standInIdentity(page, "e2e-slow", ["bp.read"]);
  await refuse(page, "/api/v1/auth/mfa/totp/challenge", 401, "MFA_CHALLENGE_EXPIRED");
  await password(page);
  await page.getByLabel("Authenticator code").fill("123456");
  await page.getByRole("button", { name: "Verify" }).click();
  await expect(page.getByRole("alert")).toHaveText("Sign-in took too long. Enter your email and password again.");
  await expect(page.getByLabel(/^Password$/)).toBeVisible();
});

test("the token is renewed through identity before it ends", async ({ page }) => {
  const calls = await signIn(page, "e2e-renew", ["bp.read"], { ttlSeconds: 62 });
  await expect(page.getByRole("heading", { name: "Overview" })).toBeVisible();
  await expect.poll(() => calls.filter((c) => c === "/api/v1/auth/refresh").length, { timeout: 10_000 }).toBeGreaterThan(0);
  await expect(page.getByRole("heading", { name: "Overview" })).toBeVisible();
});
