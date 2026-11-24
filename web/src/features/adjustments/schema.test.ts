import { describe, expect, test } from "bun:test";
import { needsSecondPerson, newAdjustmentSchema } from "./schema";

describe("new adjustment form", () => {
  const ok = { user_id: "u_42", amount: "-25", reason: "duplicate post" };
  test("valid input becomes the API body", () => {
    expect(newAdjustmentSchema.parse(ok)).toEqual({ user_id: "u_42", amount: -25, reason: "duplicate post" });
  });
  test("amount must be a whole number other than 0", () => {
    for (const amount of ["0", "1.5", "abc", "", "1e3"]) {
      expect(newAdjustmentSchema.safeParse({ ...ok, amount }).success).toBe(false);
    }
  });
  test("user and reason are required", () => {
    expect(newAdjustmentSchema.safeParse({ ...ok, user_id: "  " }).success).toBe(false);
    expect(newAdjustmentSchema.safeParse({ ...ok, reason: "dup" }).success).toBe(false);
  });
  test("above 1,000 points alone needs a second person (the server also counts 24 h and daily sums)", () => {
    expect(needsSecondPerson(1000)).toBe(false);
    expect(needsSecondPerson(-1001)).toBe(true);
  });
});
