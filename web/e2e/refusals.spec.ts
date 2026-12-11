import { expect, type Locator, type Page, test } from "@playwright/test";
import { signIn } from "./fixtures/login";

// A refused decision re-reads its item before the refusal reaches the dialog (TanStack Query awaits
// onError and onSettled). Here someone else has decided the item by then: the stand-in refuses every
// decision and answers each later read with the decided item. The dialog keeps the refusal, and the
// item it was opened on, until staff close it.
const at = "2026-12-01T03:00:00Z";
const other = { decided_by: "e2e-someone-else", decided_at: at };
const ok = (data: unknown) => ({ status: 200, contentType: "application/json", body: JSON.stringify({ success: true, data }) });
const refuse = (code: string, message: string) => ({
  status: 409,
  contentType: "application/json",
  body: JSON.stringify({ success: false, error: { code, message } }),
});

type Case = {
  name: string;
  url: string;
  // Each read answers from the path of the refused decision (null until one is sent).
  reads: [RegExp, (decided: string | null) => unknown][];
  decide: RegExp;
  code: string;
  message: string;
  button: string;
  dialog: string;
  summary: string;
  scope?: (page: Page) => Locator;
};

const ADJ = "1b4e28ba-2fa1-41d2-883f-0016d3cca427";
const adjustment = (decided: string | null) => ({
  id: ADJ,
  user_id: "u_e2e_adj",
  amount: 2000,
  reason: "e2e event prize",
  requested_by: "e2e-requester",
  requested_at: at,
  needs_approval: true,
  target: "points",
  status: "pending",
  ...(decided && { ...other, status: decided.endsWith("/approve") ? "approved" : "rejected" }),
});

const ISSUE = "2c5f39cb-3fb2-42e3-994f-1127e4ddb538";
const issue = (decided: string | null) => ({
  id: ISSUE,
  kind: "issue",
  account_id: "sponsor:e2e_issue",
  amount: 1000,
  lak_paid: 12_000,
  reason: "e2e sponsor purchase",
  requested_by: "e2e-requester",
  created_at: at,
  status: "pending",
  ...(decided && { ...other, status: decided.endsWith("/approve") ? "approved" : "rejected" }),
});

const REVIEW = "rv_e2e_refused";
const review = (decided: string | null) => ({
  review_id: REVIEW,
  user_id: "u_e2e_rev",
  written_at: at,
  action_day: "2026-12-01",
  stars: 5,
  text_length: 240,
  photo_count: 1,
  video_count: 0,
  visited: true,
  qualified: true,
  points: 20,
  outcome: "flagged",
  status: "flagged",
  flags: ["duplicate_text"],
  spot_check: false,
  paid: 0,
  taken_back: 0,
  written_off: 0,
  overdue: false,
  ...(decided ? { ...other, status: "rejected", outcome: "rejected" } : { queue: "flagged", queued_at: at, due_at: at }),
});

const payment = (id: string, vendor_id: string, decided: string | null) => ({
  id,
  kind: "payment",
  vendor_id,
  month: "2026-11",
  amount_lak: 100_000,
  bank_reference: `BCEL-${vendor_id}`,
  reason: "e2e monthly payment",
  requested_by: "e2e-requester",
  created_at: at,
  status: "pending",
  ...(decided?.includes(id) && { ...other, status: decided.endsWith("/approve") ? "approved" : "rejected" }),
});
const PAY_A = "3d6a4adc-40c3-43f4-8a5f-2238f5eec649";
const PAY_B = "4e7b5bed-51d4-4405-9b6f-3349a6ffd75a";
const DISPUTE = "5f8c6cfe-62e5-4516-8c7f-445ab7aae86b";
const statement = (decided: string | null) => ({
  vendor_id: "v_e2e_refused",
  month: "2026-11",
  from: "2026-11-01",
  to: "2026-11-30",
  ready_on: "2026-12-05",
  disputes_by: "2026-12-10",
  pay_by: "2026-12-15",
  ready: true,
  opening_lak: 0,
  owed_lak: 100_000,
  owed_lines: 1,
  paid_lak: 0,
  refunded_lak: 0,
  closing_lak: 100_000,
  difference_lak: 0,
  held_lak: 0,
  payable_now_lak: 100_000,
  unposted_vouchers: 0,
  unposted_lak: 0,
  lines: [],
  disputes: [
    {
      id: DISPUTE,
      vendor_id: "v_e2e_refused",
      month: "2026-11",
      held_lak: 0,
      reason: "e2e vendor says a voucher is missing",
      opened_by: "e2e-requester",
      opened_at: at,
      late: false,
      status: "open",
      ...(decided?.includes(DISPUTE) && { status: "closed", closed_by: "e2e-someone-else", closed_at: at, resolution: "found" }),
    },
  ],
  payments: [payment(PAY_A, "v_e2e_refused", decided)],
});

const VOUCHER = 4242;
const REFUND = "6a9d7d0f-73f6-4627-9d80-556bc8bbf97c";
const voucher = {
  id: VOUCHER,
  user_id: "u_e2e_vch",
  reward_id: "rw_e2e",
  vendor_id: "v_e2e",
  code: "ABCDEFGHJK",
  cost_points: 500,
  face_value_lak: 50_000,
  tripbuddy_share_lak: 10_000,
  funded_by: "tripbuddy",
  min_bill_lak: 0,
  spend_entry_id: 9,
  issued_at: at,
  expires_at: "2027-03-01T03:00:00Z",
  status: "issued",
  closed_at: null,
  refund_entry_id: null,
  bill_amount_lak: null,
  redeemed_at: null,
  scans: [],
};
const refund = (decided: string | null) => ({
  id: REFUND,
  voucher_id: VOUCHER,
  user_id: "u_e2e_vch",
  vendor_id: "v_e2e",
  cost_points: 500,
  reason: "e2e vendor closed",
  requested_by: "e2e-requester",
  requested_at: at,
  status: "pending",
  ...(decided && { ...other, status: decided.endsWith("/approve") ? "approved" : "rejected" }),
});

const BATCH = "7bae8e10-8407-4738-ae91-667cc9cc0a8d";
const EXPORT = "e7e7e7e7-0000-4000-8000-000000000009";
const payoutLine = (decided: string | null) => ({
  batch_id: BATCH,
  user_id: "u_e2e_line",
  gross_lak: 180_000,
  withholding_lak: 0,
  net_lak: 180_000,
  bank: "BCEL",
  account_last4: "7654",
  paid_anyway: false,
  deletion: false,
  late: false,
  released_hold_id: null,
  status: "open",
  cancel_cause: null,
  export_id: EXPORT,
  payout_entry_id: null,
  bank_reference: null,
  failed_reason: null,
  confirm_reason: null,
  recorded_by: null,
  recorded_at: null,
  ...(decided?.includes("/lines/") && {
    status: "paid",
    bank_reference: "BCEL-FT-OTHER",
    payout_entry_id: 88,
    recorded_by: "e2e-someone-else",
    recorded_at: at,
  }),
});
const batch = (status: "pending" | "approved") => (decided: string | null) => ({
  id: BATCH,
  kind: "monthly",
  period_month: "2026-10",
  status,
  line_count: 1,
  total_lak: 180_000,
  approved_total_lak: status === "approved" ? 180_000 : null,
  requested_by: "e2e-requester",
  requested_at: at,
  decided_by: status === "approved" ? "e2e-approver" : null,
  decided_at: status === "approved" ? at : null,
  decision_reason: null,
  closed_at: null,
  expires_at: "2026-12-04T03:00:00Z",
  lines: [payoutLine(decided)],
  exports:
    status === "approved"
      ? [
          {
            id: EXPORT,
            batch_id: BATCH,
            format: "csv",
            row_count: 1,
            file_gross_lak: 180_000,
            file_net_lak: 180_000,
            file_sha256: "a".repeat(64),
            matched: true,
            exported_by: "e2e-approver",
            exported_at: at,
          },
        ]
      : [],
  ...(decided?.endsWith(`${BATCH}/approve`) && { ...other, status: "approved", approved_total_lak: 180_000 }),
  ...(decided?.endsWith(`${BATCH}/reject`) && { ...other, status: "rejected" }),
});
const noHolds = { holds: [], waiting: { period_month: null, total_lak: 0, creators: [] } };
const hold = (id: string, user_id: string) => ({
  id,
  user_id,
  kind: "fraud_review",
  reason: "e2e fake views",
  event_id: null,
  placed_by: "e2e-requester",
  placed_at: at,
  ends_at: null,
  review_due_at: null,
  review_due: false,
  released_by: null,
  released_at: null,
  release_reason: null,
  outcome: null,
  request_id: null,
});
const HOLD_A = "8cbf9f21-9518-4849-bfa2-778ddadd1b9e";
const HOLD_B = "9dc0a032-a629-495a-8cb3-889eebee2caf";

const CAMPAIGN = "aed1b143-b73a-4a6b-9dc4-99affcff3db0";
const campaign = (decided: string | null) => ({
  id: CAMPAIGN,
  sponsor_account: "sponsor:e2e_camp",
  activity: "post",
  quota_per_user_day: 20,
  points_per_action: 10,
  starts_at: at,
  ends_at: "2027-12-01T03:00:00Z",
  status: "active",
  created_by: "e2e-requester",
  created_at: at,
  summary: { paid_points: 0, paid_users: 0, refused: {} },
  sponsor_balance: 1000,
  refunds: [],
  ...(decided && { status: "ended", ended_by: "e2e-someone-else", ended_at: at, end_reason: "e2e over" }),
});

const cases: Case[] = [
  ...(["Approve", "Reject"] as const).map((button) => ({
    name: `adjustment: ${button}`,
    url: `/adjustments/${ADJ}`,
    reads: [[new RegExp(`/api/v1/admin/adjustments/${ADJ}$`), adjustment]] satisfies Case["reads"],
    decide: new RegExp(`/api/v1/admin/adjustments/${ADJ}/(approve|reject)$`),
    code: "ALREADY_DECIDED",
    message: "this adjustment was already decided",
    button,
    dialog: button === "Approve" ? "Approve this adjustment?" : "Reject",
    summary: "e2e event prize",
  })),
  ...(["Approve", "Reject"] as const).map((button) => ({
    name: `issue request: ${button}`,
    url: `/issues/${ISSUE}`,
    reads: [[new RegExp(`/api/v1/admin/issues/${ISSUE}$`), issue]] satisfies Case["reads"],
    decide: new RegExp(`/api/v1/admin/issues/${ISSUE}/(approve|reject)$`),
    code: "ALREADY_DECIDED",
    message: "this issue request was already decided",
    button,
    dialog: button === "Approve" ? "Approve this request?" : "Reject",
    summary: "e2e sponsor purchase",
  })),
  ...(["Approve", "Reject"] as const).map((button) => ({
    name: `review: ${button}`,
    url: `/reviews?review=${REVIEW}`,
    reads: [[new RegExp(`/api/v1/admin/reviews/${REVIEW}$`), review]] satisfies Case["reads"],
    decide: new RegExp(`/api/v1/admin/reviews/${REVIEW}/(approve|reject)$`),
    code: "REVIEW_NOT_IN_QUEUE",
    message: "this review is not in the queue",
    button,
    dialog: button === "Approve" ? "Approve this review?" : "Reject this review?",
    summary: REVIEW,
    scope: (page: Page) => page.getByRole("dialog", { name: "Review", exact: true }),
  })),
  ...(["Approve", "Reject"] as const).map((button) => ({
    name: `vendor statement payment: ${button}`,
    url: "/vendors/v_e2e_refused?month=2026-11",
    reads: [[/\/api\/v1\/admin\/vendors\/v_e2e_refused\/statement\?month=2026-11$/, statement]] satisfies Case["reads"],
    decide: /\/api\/v1\/admin\/vendor-payments\/[^/]+\/(approve|reject)$/,
    code: "ALREADY_DECIDED",
    message: "this vendor payment request was already decided",
    button,
    dialog: button === "Approve" ? "Approve this payment?" : "Reject",
    summary: "BCEL-v_e2e_refused",
  })),
  {
    name: "vendor statement dispute: Close dispute",
    url: "/vendors/v_e2e_refused?month=2026-11",
    reads: [[/\/api\/v1\/admin\/vendors\/v_e2e_refused\/statement\?month=2026-11$/, statement]],
    decide: /\/api\/v1\/admin\/vendor-disputes\/[^/]+\/close$/,
    code: "DISPUTE_CLOSED",
    message: "this vendor dispute is already closed",
    button: "Close dispute",
    dialog: "Close dispute",
    summary: "e2e vendor says a voucher is missing",
  },
  ...(["Approve", "Reject"] as const).map((button) => ({
    name: `pending vendor payments list: ${button}`,
    url: "/vendors",
    // The pending list drops the decided payment on the re-read: the next one takes its row.
    reads: [
      [
        /\/api\/v1\/admin\/vendor-payments\?status=pending$/,
        (decided: string | null) => [
          ...(decided ? [] : [payment(PAY_A, "v_e2e_first", null)]),
          payment(PAY_B, "v_e2e_second", null),
        ],
      ],
    ] satisfies Case["reads"],
    decide: /\/api\/v1\/admin\/vendor-payments\/[^/]+\/(approve|reject)$/,
    code: "ALREADY_DECIDED",
    message: "this vendor payment request was already decided",
    button,
    dialog: button === "Approve" ? "Approve this payment?" : "Reject",
    summary: "BCEL-v_e2e_first",
  })),
  ...(["Approve", "Reject"] as const).map((button) => ({
    name: `voucher refund: ${button}`,
    url: `/vouchers/${VOUCHER}`,
    reads: [
      [new RegExp(`/api/v1/admin/vouchers/${VOUCHER}$`), () => voucher],
      [new RegExp(`/api/v1/admin/voucher-refunds\\?voucher_id=${VOUCHER}&`), (d: string | null) => [refund(d)]],
    ] satisfies Case["reads"],
    decide: new RegExp(`/api/v1/admin/voucher-refunds/${REFUND}/(approve|reject)$`),
    code: "ALREADY_DECIDED",
    message: "this refund request was already decided",
    button,
    dialog: button === "Approve" ? "Refund this voucher?" : "Reject",
    summary: "e2e vendor closed",
  })),
  ...(["Approve", "Reject"] as const).map((button) => ({
    name: `payout batch: ${button}`,
    url: `/payouts/${BATCH}`,
    reads: [
      [new RegExp(`/api/v1/admin/payouts/${BATCH}$`), batch("pending")],
      [/\/api\/v1\/admin\/payouts\/holds$/, () => noHolds],
    ] satisfies Case["reads"],
    decide: new RegExp(`/api/v1/admin/payouts/${BATCH}/(approve|reject)$`),
    code: "ALREADY_DECIDED",
    message: "this payout batch was already decided",
    button,
    dialog: button === "Approve" ? "Approve payout batch" : "Reject",
    summary: "2026-10",
  })),
  ...(["Paid", "Failed"] as const).map((button) => ({
    name: `payout line: ${button}`,
    url: `/payouts/${BATCH}`,
    reads: [
      [new RegExp(`/api/v1/admin/payouts/${BATCH}$`), batch("approved")],
      [/\/api\/v1\/admin\/payouts\/holds$/, () => noHolds],
    ] satisfies Case["reads"],
    decide: new RegExp(`/api/v1/admin/payouts/${BATCH}/lines/u_e2e_line/(paid|failed)$`),
    code: "LINE_NOT_OPEN",
    message: "this line cannot be recorded: it is not open",
    button,
    dialog: button === "Paid" ? "Record the transfer" : "Record a failed transfer",
    summary: "u_e2e_line",
  })),
  {
    name: "payout hold: Release",
    url: "/payouts/holds",
    // The open holds drop the released one on the re-read: the next one takes its row.
    reads: [
      [
        /\/api\/v1\/admin\/payouts\/holds$/,
        (decided) => ({ ...noHolds, holds: [...(decided ? [] : [hold(HOLD_A, "u_e2e_first")]), hold(HOLD_B, "u_e2e_second")] }),
      ],
    ],
    decide: /\/api\/v1\/admin\/payouts\/holds\/[^/]+\/release$/,
    code: "HOLD_RELEASED",
    message: "this hold was already released",
    button: "Release",
    dialog: "Release hold",
    summary: "u_e2e_first",
  },
  {
    name: "campaign: End campaign",
    url: `/campaigns/${CAMPAIGN}`,
    reads: [[new RegExp(`/api/v1/admin/campaigns/${CAMPAIGN}$`), campaign]],
    decide: new RegExp(`/api/v1/admin/campaigns/${CAMPAIGN}/end$`),
    code: "CAMPAIGN_ENDED",
    message: "this campaign has already ended",
    button: "End campaign",
    dialog: "End this campaign?",
    summary: "1,000",
  },
];

for (const [n, c] of cases.entries()) {
  test(`${c.name}: someone else decided first, the refusal stays until the dialog is closed`, async ({ page }) => {
    let decided: string | null = null;
    for (const [re, answer] of c.reads) {
      await page.route(re, (r) => (r.request().method() === "GET" ? r.fulfill(ok(answer(decided))) : r.fallback()));
    }
    await page.route(c.decide, (r) => {
      decided = new URL(r.request().url()).pathname;
      return r.fulfill(refuse(c.code, c.message));
    });
    await page.addInitScript(() => localStorage.setItem("lang", "en"));
    // One staff member per case: the staff API limits reads per person (STAFF_READS_PER_MINUTE).
    await signIn(page, `e2e-refusal-${n}`, ["bp.read", "bp.adjust", "bp.approve", "bp.payout"]);
    await expect(page.locator("#sidebar")).toBeVisible();
    await page.goto(c.url);
    const buttons = (c.scope?.(page) ?? page.getByRole("main")).getByRole("button", { name: c.button, exact: true });
    await expect(buttons.first()).toBeVisible();
    const before = await buttons.count();

    await buttons.first().click();
    const dialog = page.getByRole("dialog", { name: c.dialog, exact: true });
    for (const box of await dialog.getByRole("textbox").all()) await box.fill("e2e refusal reason");
    const reread = page.waitForResponse((r) => r.request().method() === "GET" && c.reads.some(([re]) => re.test(r.url())));
    await dialog.getByRole("button", { name: c.button, exact: true }).click();
    await reread;
    await expect(dialog.getByRole("alert")).toContainText(`${c.code}: ${c.message}`);
    await expect(dialog).toContainText(c.summary);
    await dialog.getByRole("button", { name: "Cancel" }).click();
    await expect(dialog).toHaveCount(0);
    await expect(buttons).toHaveCount(before - 1);
  });
}

// Any refetch can move rows, not only a refusal's re-read: here the window regains focus after the
// list went stale, hold 1 has left the open holds and hold 3 has joined. A Release dialog opened on
// hold 1 must never switch to another hold, nor send another hold's id.
test("creator cash open holds: a refetch that moves the rows never hands the open Release dialog another hold", async ({
  page,
}) => {
  const hold = (id: number, user_id: string) => ({
    id,
    month: "2026-10",
    user_id,
    amount_lak: 430_770,
    state: "open",
    created_at: "2026-11-14T19:00:01Z",
  });
  let moved = false;
  const posted: { hold_id?: number }[] = [];
  await page.route(/\/api\/v1\/admin\/creators\?/, (r) => r.fulfill(ok([])));
  await page.route(/\/api\/v1\/admin\/creator-cash\/closes$/, (r) => r.fulfill(ok([])));
  await page.route(/\/api\/v1\/admin\/creator-cash\/holds\?/, (r) =>
    r.fulfill(
      ok(moved ? [hold(2, "u_cash_second"), hold(3, "u_cash_third")] : [hold(1, "u_cash_first"), hold(2, "u_cash_second")]),
    ),
  );
  await page.route(/\/api\/v1\/admin\/adjustments$/, (r) => {
    posted.push(r.request().postDataJSON());
    return r.fulfill({
      status: 201,
      contentType: "application/json",
      body: JSON.stringify({ success: true, data: { id: "adj-1", status: "pending", target: "creator_cash" } }),
    });
  });
  await page.clock.install();
  await page.addInitScript(() => localStorage.setItem("lang", "en"));
  await signIn(page, "e2e-refusal-cash-holds", ["bp.read", "bp.adjust", "bp.report"]);
  await expect(page.locator("#sidebar")).toBeVisible();
  await page.goto("/creators");
  const table = page.getByRole("table", { name: "Open holds" });
  await table.getByRole("row").filter({ hasText: "u_cash_first" }).getByRole("button", { name: "Release" }).click();
  const dialog = page.getByRole("dialog", { name: "Release the hold", exact: true });
  await expect(dialog).toContainText("u_cash_first");

  moved = true;
  const refetch = page.waitForResponse((r) => r.url().includes("/api/v1/admin/creator-cash/holds?"));
  await page.clock.fastForward("00:30");
  await page.evaluate(() => window.dispatchEvent(new Event("visibilitychange")));
  await refetch;
  await expect(page.locator("main table").filter({ hasText: "u_cash_third" })).toHaveCount(1);
  await expect(page.getByRole("dialog").filter({ hasText: "u_cash_second" })).toHaveCount(0);
  if ((await dialog.count()) > 0) {
    await expect(dialog).toContainText("u_cash_first");
    await dialog.getByRole("textbox").last().fill("budget allows it now");
    await dialog.getByRole("button", { name: "Release" }).click();
    await expect.poll(() => posted.length).toBe(1);
  }
  expect(posted.map((p) => p.hold_id).filter((id) => id !== 1)).toEqual([]);
});
