import { describe, expect, test } from "bun:test";
import { foundingWindow, parseCreatorSearch, targetNumbers } from "./creators";

describe("creators list search", () => {
  test("keeps the contract's values", () => {
    expect(parseCreatorSearch({ basis: "founding", payout_ready: "true" })).toEqual({ basis: "founding", payout_ready: "true" });
    expect(parseCreatorSearch({ basis: "none", payout_ready: false })).toEqual({ basis: "none", payout_ready: "false" });
  });
  test("drops anything else", () => {
    expect(parseCreatorSearch({ basis: "gold", payout_ready: "yes" })).toEqual({ basis: undefined, payout_ready: undefined });
    expect(parseCreatorSearch({})).toEqual({ basis: undefined, payout_ready: undefined });
  });
});

describe("target line", () => {
  test("groups thousands like the rest of the dashboard", () => {
    expect(
      targetNumbers({ month: "2026-12", met: true, followers: 240, followers_target: 100, views_30d: 3150, views_target: 1500 }),
    ).toEqual({ followers: "240", followersTarget: "100", views: "3,150", viewsTarget: "1,500" });
  });
});

describe("founding window", () => {
  test("both days or nothing", () => {
    expect(foundingWindow("2026-12-17", "2027-12-16")).toBe("2026-12-17 – 2027-12-16");
    expect(foundingWindow(null, null)).toBeNull();
    expect(foundingWindow("2026-12-17", null)).toBeNull();
  });
});
