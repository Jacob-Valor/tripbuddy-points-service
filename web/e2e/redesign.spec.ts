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

test("a wallet whose older page fails stops loading, says so, and retries once per click", async ({ page }) => {
  // Page 1: 50 entries from the last few hours, so the page wants more to cover 30 days.
  // Page 2 always fails.
  const now = Date.now();
  const entries = Array.from({ length: 50 }, (_, k) => ({
    id: 900 - k,
    user_id: "u_e2e_fail",
    type: "earn",
    category: "play",
    amount: 10,
    created_at: new Date(now - k * 60_000).toISOString(),
    source_type: "rule",
    source_id: String(k),
  }));
  let older = 0;
  await page.route(/\/api\/v1\/admin\/wallets\/u_e2e_fail/, (r) => {
    if (new URL(r.request().url()).searchParams.has("before")) {
      older++;
      return r.fulfill({
        status: 500,
        contentType: "application/json",
        body: '{"success":false,"error":{"code":"INTERNAL","message":"boom","status_code":500}}',
      });
    }
    const data = { balance: 500, locked: 500, spendable: 0, last_activity_at: entries[0]?.created_at, entries, next_before: 851 };
    return r.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ success: true, data }) });
  });
  await signIn(page, "e2e-wallet-fail", ["bp.read"]);
  await expect(page.getByRole("heading", { name: "Overview" })).toBeVisible();
  await page.goto("/wallets/u_e2e_fail");
  // One attempt is the request plus the query client's two 5xx retries.
  await expect(page.getByText("Couldn't load older entries.")).toBeVisible({ timeout: 10_000 });
  await expect(page.getByText("Loading the last 30 days…")).toHaveCount(0);
  const perAttempt = older;
  expect(perAttempt).toBeLessThanOrEqual(3);
  await page.waitForTimeout(4000);
  expect(older).toBe(perAttempt);
  await page.getByRole("button", { name: "Retry" }).click();
  await page.waitForTimeout(5000);
  await expect(page.getByText("Couldn't load older entries.")).toBeVisible();
  expect(older).toBe(2 * perAttempt);
  // The alert was re-rendered under the keyboard user: focus is back on Retry, not lost to <body>.
  await expect(page.getByRole("button", { name: "Retry" })).toBeFocused();
});

test("Show more moves focus to the first new row, says how many are shown, and a new filter starts over", async ({ page }) => {
  const now = Date.now();
  // 45 entries, one about every 22 hours, so the whole list is one page and no older page exists.
  const entries = Array.from({ length: 45 }, (_, k) => ({
    id: 700 - k,
    user_id: "u_e2e_more",
    type: k % 5 === 2 ? "spend" : "earn",
    category: k % 5 === 2 ? undefined : "daily",
    amount: k % 5 === 2 ? -20 : 10,
    created_at: new Date(now - k * 22 * 3_600_000).toISOString(),
    source_type: "rule",
    source_id: String(k),
  }));
  await page.route(/\/api\/v1\/admin\/wallets\/u_e2e_more/, (r) => {
    const data = { balance: 1000, locked: 0, spendable: 1000, last_activity_at: entries[0]?.created_at, entries };
    return r.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ success: true, data }) });
  });
  await signIn(page, "e2e-wallet-more", ["bp.read"]);
  await expect(page.getByRole("heading", { name: "Overview" })).toBeVisible();
  await page.goto("/wallets/u_e2e_more");
  const activity = page.getByRole("region", { name: "Activity" });
  const rows = activity.getByRole("listitem");
  await expect(rows.first()).toBeVisible();
  const first = await rows.count();
  expect(first).toBeLessThan(45);
  await page.getByRole("button", { name: /^Show \d+ more$/ }).click();
  await expect(rows.nth(first).getByRole("button")).toBeFocused();
  const second = await rows.count();
  await expect(activity.getByText(`Activity shows ${second} of 45 entries`)).toBeAttached();
  await activity.getByRole("button", { name: "Spent", exact: true }).click();
  await activity.getByRole("button", { name: "All", exact: true }).click();
  await expect(rows).toHaveCount(first);
});
