import { expect, test } from "bun:test";
import { laoToday, paymentSchema, statementStage, VENDOR_ID, vendorStatementGap } from "./vendors";

test("the statement adds up: closing = opening + owed + paid + refunded", () => {
  expect(
    vendorStatementGap({ opening_lak: 17_500, owed_lak: 9_999, paid_lak: -17_500, refunded_lak: 0, closing_lak: 9_999 }),
  ).toBe(0);
  expect(vendorStatementGap({ opening_lak: 0, owed_lak: 100, paid_lak: 0, refunded_lak: 0, closing_lak: 90 })).toBe(-10);
});

test("Lao day: 17:00 UTC is already the next day in Vientiane", () => {
  expect(laoToday(new Date("2026-12-02T16:59:00Z"))).toBe("2026-12-02");
  expect(laoToday(new Date("2026-12-02T17:00:00Z"))).toBe("2026-12-03");
});

test("statement stage follows the 3rd / 7th / 10th calendar", () => {
  const s = { ready: true, disputes_by: "2026-12-07", pay_by: "2026-12-10", payable_now_lak: 500 };
  expect(statementStage({ ...s, ready: false }, new Date("2026-12-02T03:00:00Z"))).toBe("not_ready");
  expect(statementStage(s, new Date("2026-12-07T03:00:00Z"))).toBe("disputes");
  expect(statementStage(s, new Date("2026-12-09T03:00:00Z"))).toBe("to_pay");
  expect(statementStage(s, new Date("2026-12-11T03:00:00Z"))).toBe("overdue");
  expect(statementStage({ ...s, payable_now_lak: 0 }, new Date("2026-12-11T03:00:00Z"))).toBe("settled");
});

test("payment form: whole LAK, a bank reference, the server's reason length, never above what is payable", () => {
  const schema = paymentSchema({ min_reason_len: 5 }, "v1", "2026-11", 17_500);
  const ok = { kind: "payment" as const, amount: " 17500 ", bank_reference: " BCEL 1 ", reason: "November statement" };
  expect(schema.parse(ok)).toEqual({
    kind: "payment",
    vendor_id: "v1",
    month: "2026-11",
    amount_lak: 17_500,
    bank_reference: "BCEL 1",
    reason: "November statement",
  });
  for (const bad of [
    { ...ok, amount: "17501" },
    { ...ok, amount: "1.5" },
    { ...ok, amount: "0" },
    { ...ok, bank_reference: "  " },
    { ...ok, reason: "ok" },
  ]) {
    expect(schema.safeParse(bad).success).toBe(false);
  }
  // A refund is above what is payable when the statement was paid; the server checks what was paid.
  expect(schema.safeParse({ ...ok, kind: "refund", amount: "20000" }).success).toBe(true);
});

test("vendor id grammar matches the server's", () => {
  expect(VENDOR_ID.test("vendor_01-a")).toBe(true);
  expect(VENDOR_ID.test("v 1")).toBe(false);
  expect(VENDOR_ID.test("")).toBe(false);
});
