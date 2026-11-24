import { describe, expect, test } from "bun:test";
import { needsSecondPerson, newAdjustmentSchema } from "./schema";

// What /me says (the Go values at the time of writing); the form takes them as they come.
const settings = { approval_threshold: 1000, max_amount: 1_000_000, min_reason_len: 5 };

describe("new adjustment form", () => {
  const schema = newAdjustmentSchema(settings);
  const ok = { user_id: "u_42", amount: "-25", reason: "duplicate post" };
  test("valid input becomes the API body", () => {
    expect(schema.parse(ok)).toEqual({ user_id: "u_42", amount: -25, reason: "duplicate post" });
  });
  test("amount must be a whole number other than 0", () => {
    for (const amount of ["0", "1.5", "abc", "", "1e3"]) {
      expect(schema.safeParse({ ...ok, amount }).success).toBe(false);
    }
  });
  test("amount stays within the server's cap in either direction", () => {
    expect(schema.safeParse({ ...ok, amount: "1000000" }).success).toBe(true);
    expect(schema.safeParse({ ...ok, amount: "-1000001" }).success).toBe(false);
    expect(newAdjustmentSchema({ ...settings, max_amount: 500 }).safeParse({ ...ok, amount: "501" }).success).toBe(false);
  });
  test("user and reason are required, the reason at the server's length", () => {
    expect(schema.safeParse({ ...ok, user_id: "  " }).success).toBe(false);
    expect(schema.safeParse({ ...ok, reason: "dup" }).success).toBe(false);
    expect(newAdjustmentSchema({ ...settings, min_reason_len: 3 }).safeParse({ ...ok, reason: "dup" }).success).toBe(true);
  });
  test("above the server's threshold alone needs a second person (the server also counts 24 h and daily sums)", () => {
    expect(needsSecondPerson(1000, settings)).toBe(false);
    expect(needsSecondPerson(-1001, settings)).toBe(true);
    expect(needsSecondPerson(600, { approval_threshold: 500 })).toBe(true);
  });
});
