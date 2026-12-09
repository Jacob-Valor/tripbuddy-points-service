import { expect, test } from "@playwright/test";
import { signIn } from "./fixtures/login";
import { fundedSponsor } from "./funds";

test("campaigns: one active per sponsor, ending asks the unused points back, B approves the refund", async ({
  browser,
  request,
}) => {
  const ts = Date.now();
  const account = await fundedSponsor(request, `e2e_c_${ts}`, 1000);
  const a = await browser.newPage();
  await a.addInitScript(() => localStorage.setItem("lang", "en"));
  await signIn(a, `e2e-ca-${ts}`, ["bp.read", "bp.adjust"]);
  await a.getByRole("link", { name: "Campaigns" }).first().click();
  const create = async () => {
    await a.getByRole("button", { name: "New campaign" }).click();
    const form = a.getByRole("dialog");
    await form.getByLabel("Sponsor account").selectOption({ value: account });
    await form.getByLabel("Activity", { exact: true }).fill("post");
    await form.getByLabel(/^Points per user per Lao day/).fill("20");
    await form.getByLabel(/^Points per completed activity/).fill("10");
    await form.getByLabel("Starts (Vientiane time)").fill("2026-12-01T00:00");
    await form.getByLabel("Ends (Vientiane time)").fill("2027-12-01T00:00");
    await form.getByRole("button", { name: "Create campaign" }).click();
    return form;
  };
  await create();
  await a.waitForURL(/\/campaigns\/[0-9a-f-]{36}$/);
  const page = a.url();
  await a.goto("/campaigns");
  const again = await create();
  await expect(again.getByRole("alert")).toContainText("CAMPAIGN_RUNNING");
  await a.goto(page);
  await a.getByRole("button", { name: "End campaign" }).click();
  const end = a.getByRole("dialog");
  await expect(end).toContainText("1,000 points asked back in 1 refund requests");
  await end.getByLabel("Reason (at least 5 characters)").fill("e2e campaign over");
  await end.getByRole("button", { name: "End campaign" }).click();
  const refunds = a.getByRole("table", { name: "Issue log" });
  await expect(refunds.getByRole("row")).toHaveCount(2);
  await expect(refunds).toContainText("−1,000");
  await refunds.getByRole("link").first().click();
  await a.waitForURL(/\/issues\/[0-9a-f-]{36}$/);

  const b = await browser.newPage();
  await b.addInitScript(() => localStorage.setItem("lang", "en"));
  await signIn(b, `e2e-cb-${ts}`, ["bp.read", "bp.approve"]);
  await expect(b.getByRole("heading", { name: "Overview" })).toBeVisible();
  await b.goto(a.url());
  await b.getByRole("button", { name: "Approve" }).click();
  await b.getByRole("dialog").getByRole("button", { name: "Approve" }).click();
  await expect(b.getByRole("main").getByText("Approved", { exact: true })).toBeVisible();
  await b.goto(`/accounts/${account}`);
  await expect(b.getByRole("table", { name: "Slices" })).toBeVisible();
  await expect(b.locator("#main .text-3xl")).toHaveText("0");
});
