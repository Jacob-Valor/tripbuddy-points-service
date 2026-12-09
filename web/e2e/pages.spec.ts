import { expect, test } from "@playwright/test";
import { signIn } from "./fixtures/login";

test.beforeEach(async ({ page }) => {
  await page.addInitScript(() => localStorage.setItem("lang", "en"));
});

const ALERTS_API = /\/api\/v1\/admin\/alerts(\?|$)/;

test("alerts page lists open and resolved alerts with their state", async ({ page }) => {
  const data = [
    { id: 1, rule: "velocity", severity: "P1", summary: "E2E open alert", opened_at: "2026-11-30T03:00:00Z", resolved: false },
    {
      id: 2,
      rule: "large_adjust",
      severity: "P2",
      summary: "E2E resolved alert",
      opened_at: "2026-11-29T03:00:00Z",
      acked_by: "ops",
      resolved: true,
    },
  ];
  await page.route(ALERTS_API, (r) =>
    r.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ success: true, data }) }),
  );
  await signIn(page, "e2e-alerts", ["bp.read"]);
  await expect(page.getByRole("heading", { name: "Overview" })).toBeVisible();
  await page.goto("/alerts");
  await expect(page.getByRole("heading", { name: "Alerts", exact: true })).toBeVisible();
  const table = page.getByRole("table", { name: "Alerts" });
  const open = table.getByRole("row").filter({ hasText: "E2E open alert" });
  const resolved = table.getByRole("row").filter({ hasText: "E2E resolved alert" });
  await expect(open.getByText("Open", { exact: true })).toBeVisible();
  await expect(resolved.getByText("Resolved", { exact: true })).toBeVisible();
  await expect(open.getByText("Resolved", { exact: true })).toHaveCount(0);
  await expect(table.getByText("Nothing here yet.")).toHaveCount(0);
});

test("alerts page says there are none when the list is empty", async ({ page }) => {
  await page.route(ALERTS_API, (r) =>
    r.fulfill({ status: 200, contentType: "application/json", body: JSON.stringify({ success: true, data: [] }) }),
  );
  await signIn(page, "e2e-alerts-empty", ["bp.read"]);
  await expect(page.getByRole("heading", { name: "Overview" })).toBeVisible();
  await page.goto("/alerts");
  const table = page.getByRole("table", { name: "Alerts" });
  await expect(table.getByText("Nothing here yet.")).toBeVisible();
  await expect(table.getByText(/^(Open|Resolved)$/)).toHaveCount(0);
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

for (const lang of ["en", "lo"] as const) {
  test(`every Funds page renders its heading without console errors (${lang})`, async ({ page }) => {
    const errors: string[] = [];
    page.on("console", (m) => {
      if (m.type() === "error") errors.push(m.text());
    });
    await page.addInitScript((l) => localStorage.setItem("lang", l), lang);
    await signIn(page, `e2e-funds-${lang}`, ["bp.read", "bp.adjust", "bp.approve", "bp.report"]);
    await expect(page.locator("#sidebar")).toBeVisible();
    const pages: [string, RegExp][] = [
      ["/issues", lang === "en" ? /^Issue log$/ : /^ບັນທຶກການອອກຄະແນນ$/],
      ["/accounts", lang === "en" ? /^Accounts$/ : /^ບັນຊີ$/],
      ["/accounts/budget:reserve", /^budget:reserve$/],
      ["/campaigns", lang === "en" ? /^Campaigns$/ : /^ແຄມເປນ$/],
      ["/statements", lang === "en" ? /^Sponsor statements$/ : /^ໃບແຈ້ງຍອດຜູ້ສະໜັບສະໜູນ$/],
    ];
    for (const [path, name] of pages) {
      await page.goto(path);
      await expect(page.getByRole("heading", { level: 1, name })).toBeVisible();
    }
    expect(errors).toEqual([]);
  });
}
