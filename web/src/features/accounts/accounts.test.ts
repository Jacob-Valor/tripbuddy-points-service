import { expect, test } from "bun:test";
import { sliceGap, sortAccounts } from "./accounts";

test("reserve, budgets, sponsors, then anything else", () => {
  const list = [
    { id: "sponsor:s_b", kind: "sponsor" },
    { id: "end:redeemed", kind: "end" },
    { id: "budget:habit", kind: "budget" },
    { id: "budget:reserve", kind: "budget" },
    { id: "sponsor:s_a", kind: "sponsor" },
  ] as { id: string; kind: "budget" | "sponsor" }[];
  expect(sortAccounts(list).map((a) => a.id)).toEqual([
    "budget:reserve",
    "budget:habit",
    "sponsor:s_a",
    "sponsor:s_b",
    "end:redeemed",
  ]);
});

test("slices that do not sum to the balance are a gap", () => {
  const slices = Array(16).fill(0);
  slices[3] = 1000;
  expect(sliceGap({ balance: 1000, slices })).toBe(0);
  expect(sliceGap({ balance: 1001, slices })).toBe(1);
});
