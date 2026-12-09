import { expect, type Page, test } from "@playwright/test";
import { CODE, ENROLMENT_CODE, RECOVERY, signIn, standIn } from "./fixtures/login";

test.beforeEach(async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem("lang", "en"));
});

const refuse = (page: Page, path: string, status: number, code: string, details?: object) =>
  page.route(`**${path}`, (r) =>
    r.fulfill({
      status,
      contentType: "application/json",
      body: JSON.stringify({ success: false, error: { code, message: "the server's own words", details } }),
    }),
  );

async function password(page: Page, email = "e2e-staff@tripbuddy.la") {
  await page.goto("/login");
  await page.getByLabel("Email").fill(email);
  await page.getByLabel(/^Password$/).fill("dev-password");
  await page.getByRole("button", { name: "Sign in" }).click();
}

async function code(page: Page, value: string) {
  await page.getByLabel("Authenticator code").fill(value);
  await page.getByRole("button", { name: "Verify" }).click();
}

test("a wrong password at the backend stays on the password step with our words", async ({ page }) => {
  const calls = await standIn(page, "e2e-wrong", ["bp.read"]);
  await refuse(page, "/api/v1/auth/login", 401, "INVALID_CREDENTIALS");
  await password(page);
  await expect(page.getByRole("alert")).toHaveText("Wrong email or password.");
  await expect(page).toHaveURL(/\/login/);
  await expect(page.getByRole("button", { name: "Sign in" })).toBeEnabled();
  expect(calls).toEqual([]);
});

test("a locked backend account says when to try again", async ({ page }) => {
  await refuse(page, "/api/v1/auth/login", 423, "ACCOUNT_LOCKED", { seconds_until_unlock: 840 });
  await password(page);
  await expect(page.getByRole("alert")).toHaveText("Too many wrong attempts: this account is locked. Try again in 14 min.");
});

test("a wrong code stays on the code step; a recovery code opens the session; sign out forgets it", async ({ page }) => {
  const calls = await standIn(page, "e2e-recovery", ["bp.read"]);
  await password(page, "e2e-recovery@tripbuddy.la");
  await code(page, "000000");
  await expect(page.getByRole("alert")).toHaveText("That code is not right. Check your authenticator app and try again.");

  await page.getByRole("button", { name: "Use a recovery code instead" }).click();
  await page.getByLabel("Recovery code").fill(RECOVERY);
  await page.getByRole("button", { name: "Verify" }).click();
  await expect(page.getByRole("heading", { name: "Overview" })).toBeVisible();

  await page.getByRole("button", { name: "Account and settings" }).click();
  await page.getByRole("menuitem", { name: "Sign out" }).click();
  await expect(page).toHaveURL(/\/login/);
  await page.goto("/");
  await expect(page).toHaveURL(/\/login/);
  expect(calls).toEqual(["backend /login", "staff/session", "staff/session"]);
});

test("five wrong codes: identity's lock says 15 minutes", async ({ page }) => {
  await standIn(page, "e2e-locked", ["bp.read"]);
  await refuse(page, "/api/v1/auth/staff/session", 423, "ACCOUNT_LOCKED");
  await password(page);
  await code(page, CODE);
  await expect(page.getByRole("alert")).toHaveText("Five wrong codes: sign-in is locked for 15 minutes. Try again later.");
  await expect(page.getByLabel("Authenticator code")).toBeVisible();
});

test("an account identity grants nothing goes back to the password step", async ({ page }) => {
  await standIn(page, "e2e-nogrant", ["bp.read"]);
  await refuse(page, "/api/v1/auth/staff/session", 403, "AUTHORIZATION_ERROR");
  await password(page);
  await code(page, CODE);
  await expect(page.getByRole("alert")).toHaveText("Your account has no Buddy Point permissions.");
  await expect(page.getByLabel(/^Password$/)).toBeVisible();
});

test("an account without an authenticator enrols with its code, then signs in with the first code", async ({ page }) => {
  const calls = await standIn(page, "e2e-enrol", ["bp.read"], { enrolled: false });
  await password(page, "e2e-enrol@tripbuddy.la");
  await code(page, CODE);
  await expect(page.getByRole("alert")).toHaveText(
    "Your authenticator is not set up yet. Enter the enrolment code your team lead gave you.",
  );

  await page.getByLabel("Enrolment code").fill("used-code");
  await page.getByRole("button", { name: "Set up" }).click();
  await expect(page.getByRole("alert")).toHaveText(/That enrolment code does not work/);

  await page.getByLabel("Enrolment code").fill(ENROLMENT_CODE);
  await page.getByRole("button", { name: "Set up" }).click();
  await expect(page.getByRole("link", { name: "Open in authenticator app" })).toHaveAttribute(
    "href",
    "otpauth://totp/TripBuddy:e2e-enrol?secret=JBSWY3DPEHPK3PXP&issuer=TripBuddy",
  );
  await expect(page.getByText("JBSWY3DPEHPK3PXP", { exact: true })).toBeVisible();
  await expect(page.getByRole("list", { name: "Recovery code" }).getByRole("listitem")).toHaveCount(10);

  await page.getByRole("button", { name: "I saved them: continue" }).click();
  await code(page, CODE);
  await expect(page.getByRole("heading", { name: "Overview" })).toBeVisible();
  expect(calls).toEqual(["backend /login", "staff/session", "staff/totp/enroll", "staff/totp/enroll", "staff/session"]);
});

test("the pass is renewed through identity before it ends", async ({ page }) => {
  const calls = await signIn(page, "e2e-renew", ["bp.read"], { ttlSeconds: 62 });
  await expect(page.getByRole("heading", { name: "Overview" })).toBeVisible();
  await expect.poll(() => calls.includes("staff/refresh"), { timeout: 10_000 }).toBe(true);
  await expect(page.getByRole("heading", { name: "Overview" })).toBeVisible();
});

test("an expired backend token is refreshed at the backend, then the renewal goes through", async ({ page }) => {
  const calls = await signIn(page, "e2e-backend-expired", ["bp.read"], { ttlSeconds: 62, backendExpires: true });
  await expect(page.getByRole("heading", { name: "Overview" })).toBeVisible();
  await expect.poll(() => calls.slice(2, 5), { timeout: 10_000 }).toEqual(["staff/refresh", "backend /refresh", "staff/refresh"]);
  await expect(page.getByRole("heading", { name: "Overview" })).toBeVisible();
});
