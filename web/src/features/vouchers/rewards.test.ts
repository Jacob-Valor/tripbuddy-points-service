import { expect, test } from "bun:test";
import { rewardHidden, VENDOR_ID } from "./rewards";

test("vendor ids follow the server's pattern", () => {
  for (const ok of ["v1", "Cafe_Joma-2", "x".repeat(64)]) expect(VENDOR_ID.test(ok)).toBe(true);
  for (const bad of ["", "a b", "x".repeat(65), "v.1"]) expect(VENDOR_ID.test(bad)).toBe(false);
});

test("a reward is hidden from hidden_from on", () => {
  const now = new Date("2026-12-09T05:00:00Z");
  expect(rewardHidden({ hidden_from: null }, now)).toBe(false);
  expect(rewardHidden({ hidden_from: "2026-12-09T05:00:00Z" }, now)).toBe(true);
  expect(rewardHidden({ hidden_from: "2026-12-10T00:00:00Z" }, now)).toBe(false);
});
