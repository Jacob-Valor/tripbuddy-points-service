import { expect, test } from "bun:test";
import { reasonSchema } from "./reason";

test("a reason needs 5 characters after trimming, like the server and the audit log", () => {
  expect(reasonSchema.safeParse("  abcd  ").success).toBe(false);
  expect(reasonSchema.safeParse("ເຫດຜົນ").success).toBe(true);
  expect(reasonSchema.parse("  event prize ")).toBe("event prize");
});
