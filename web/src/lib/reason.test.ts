import { expect, test } from "bun:test";
import { reasonSchema } from "./reason";

test("a reason needs the server's minimum length after trimming, like the staff API and the audit log", () => {
  const five = reasonSchema(5);
  expect(five.safeParse("  abcd  ").success).toBe(false);
  expect(five.safeParse("ເຫດຜົນ").success).toBe(true);
  expect(five.parse("  event prize ")).toBe("event prize");
  expect(reasonSchema(8).safeParse("event").success).toBe(false);
});
