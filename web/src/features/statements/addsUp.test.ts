import { expect, test } from "bun:test";
import { previousLaoMonth, statementGap } from "./addsUp";

const s = { opening_held: 100, given: 50, returned: 5, redeemed: 30, expired: 10, taken_back: 15, closing_held: 100 };

test("the identity holds: no gap", () => {
  expect(statementGap(s)).toBe(0);
  expect(
    statementGap({ ...s, opening_held: 0, given: 0, returned: 0, redeemed: 0, expired: 0, taken_back: 0, closing_held: 0 }),
  ).toBe(0);
});

test("a difference is reported, signed", () => {
  expect(statementGap({ ...s, closing_held: 103 })).toBe(3);
  expect(statementGap({ ...s, redeemed: 31 })).toBe(1);
});

test("the default month is the Lao month before now", () => {
  expect(previousLaoMonth(new Date("2026-12-08T03:00:00Z"))).toBe("2026-11");
  // 31 Dec 17:30 UTC is already 1 January in Vientiane.
  expect(previousLaoMonth(new Date("2026-12-31T17:30:00Z"))).toBe("2026-12");
  expect(previousLaoMonth(new Date("2027-01-15T00:00:00Z"))).toBe("2026-12");
});
