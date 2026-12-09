import { describe, expect, test } from "bun:test";
import { factorPercent, laoMonth, monthOr } from "./creatorCash";

describe("creator cash months", () => {
  test("the Lao month of an instant", () => {
    // 17:30 UTC on 31 Jan is already 1 Feb in Vientiane.
    expect(laoMonth("2027-01-31T17:30:00Z")).toBe("2027-02");
    expect(laoMonth("2027-01-31T16:59:59Z")).toBe("2027-01");
  });
  test("only YYYY-MM is sent", () => {
    expect(monthOr("2026-12", "2027-01")).toBe("2026-12");
    expect(monthOr("2026-13", "2027-01")).toBe("2027-01");
    expect(monthOr("", "2027-01")).toBe("2027-01");
  });
});

describe("budget factor", () => {
  test("rounds down to a whole percent", () => {
    expect(factorPercent(1, 1)).toBe("100%");
    expect(factorPercent(3, 5)).toBe("60%");
    expect(factorPercent(5, 13)).toBe("38%");
  });
});
