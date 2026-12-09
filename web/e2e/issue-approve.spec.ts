import { expect, test } from "@playwright/test";
import { CODE, signIn } from "./fixtures/login";

const en = () => localStorage.setItem("lang", "en");

test("issue log: A requests a sponsor purchase, B approves, a refund too big stays pending, step-up and readers", async ({
  browser,
}) => {
  const ts = Date.now();
  const sid = `e2e_${ts}`;
  const a = await browser.newPage();
  await a.addInitScript(en);
  await signIn(a, `e2e-ia-${ts}`, ["bp.read", "bp.adjust", "bp.approve"]);
  await a.getByRole("link", { name: "Issue log" }).first().click();
  await a.getByRole("button", { name: "New request" }).click();
  const form = a.getByRole("dialog");
  await form.getByLabel("Into account").selectOption({ label: "New sponsor (first purchase)…" });
  await form.getByLabel("Sponsor id").fill(sid);
  await form.getByLabel(/^Points/).fill("1000");
  await expect(form.getByText("12,000 LAK")).toBeVisible();
  await form.getByLabel("Reason (at least 5 characters)").fill("e2e sponsor purchase");
  await form.getByRole("button", { name: "Send for approval" }).click();
  await a.waitForURL(/\/issues\/[0-9a-f-]{36}$/);
  await expect(a.getByRole("heading", { name: /Issue request/ })).toBeVisible();
  await expect(a.getByRole("button", { name: "Approve" })).toHaveCount(0);
  const purchase = a.url();

  const b = await browser.newPage();
  await b.addInitScript(en);
  await signIn(b, `e2e-ib-${ts}`, ["bp.read", "bp.approve"]);
  await expect(b.getByRole("heading", { name: "Overview" })).toBeVisible();
  await b.goto(purchase);
  await b.getByRole("button", { name: "Approve" }).click();
  await b.getByRole("dialog").getByRole("button", { name: "Approve" }).click();
  await expect(b.getByRole("main").getByText("Approved", { exact: true })).toBeVisible();

  await a.goto(`/accounts/sponsor:${sid}`);
  await expect(a.getByText("1,000", { exact: true }).first()).toBeVisible();
  await expect(a.getByRole("table", { name: "Slices" }).getByRole("row")).toHaveCount(17);
  await a.getByRole("button", { name: "New request" }).click();
  const refund = a.getByRole("dialog");
  await refund.getByLabel("Kind").selectOption("refund");
  await refund.getByLabel("Into account").selectOption(`sponsor:${sid}`);
  await refund.getByLabel(/^Points/).fill("2000");
  await expect(refund.getByText("Refund to sponsor")).toBeVisible();
  await refund.getByLabel("Reason (at least 5 characters)").fill("e2e refund too big");
  await refund.getByRole("button", { name: "Send for approval" }).click();
  await a.waitForURL(/\/issues\/[0-9a-f-]{36}$/);
  const refundUrl = a.url();

  await b.goto(refundUrl);
  await b.getByRole("button", { name: "Approve" }).click();
  await b.getByRole("dialog").getByRole("button", { name: "Approve" }).click();
  await expect(b.getByRole("dialog").getByRole("alert")).toHaveText(
    "The account holds fewer points than this request takes; it stays pending.",
  );
  await b.getByRole("dialog").getByRole("button", { name: "Cancel" }).click();
  await expect(b.getByRole("main").getByText("Pending", { exact: true })).toBeVisible();

  // A sign-in older than STEP_UP_MAX_AGE: the server refuses, the dashboard asks for the
  // authenticator code, identity's step-up and a refresh bring a fresh auth_time, and the same
  // approve reaches the server again (which now answers on the money).
  const stale = await browser.newPage();
  await stale.addInitScript(en);
  const identity = await signIn(stale, `e2e-is-${ts}`, ["bp.read", "bp.approve"], { authAgeSeconds: 600 });
  await expect(stale.getByRole("heading", { name: "Overview" })).toBeVisible();
  await stale.goto(refundUrl);
  await stale.getByRole("button", { name: "Approve" }).click();
  const approve = stale.getByRole("dialog", { name: "Approve this request?" });
  const stepUp = stale.getByRole("dialog", { name: "Confirm it's you" });
  await approve.getByRole("button", { name: "Approve" }).click();
  await stepUp.getByRole("button", { name: "Cancel" }).click();
  await expect(approve.getByRole("alert")).toHaveText("Confirm with your authenticator code and try again.");

  await approve.getByRole("button", { name: "Approve" }).click();
  await stepUp.getByLabel("Authenticator code").fill("000000");
  await stepUp.getByRole("button", { name: "Confirm" }).click();
  await expect(stepUp.getByRole("alert")).toHaveText("That code is not right. Check your authenticator app and try again.");
  await stepUp.getByLabel("Authenticator code").fill(CODE);
  await stepUp.getByRole("button", { name: "Confirm" }).click();
  await expect(stepUp).toBeHidden();
  await expect(approve.getByRole("alert")).toHaveText(
    "The account holds fewer points than this request takes; it stays pending.",
  );
  expect(identity.slice(-2)).toEqual(["/api/v1/auth/mfa/totp/challenge", "/api/v1/auth/refresh"]);

  const reader = await browser.newPage();
  await reader.addInitScript(en);
  await signIn(reader, `e2e-ir-${ts}`, ["bp.read"]);
  await expect(reader.getByRole("heading", { name: "Overview" })).toBeVisible();
  await reader.goto(refundUrl);
  await expect(reader.getByRole("heading", { name: /Issue request/ })).toBeVisible();
  await expect(reader.getByRole("button", { name: /Approve|Reject|Withdraw/ })).toHaveCount(0);
  await reader.goto("/issues");
  await expect(reader.getByRole("button", { name: "New request" })).toHaveCount(0);
});
