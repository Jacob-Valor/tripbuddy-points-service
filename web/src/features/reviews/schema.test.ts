import { describe, expect, test } from "bun:test";
import { approveReasonSchema } from "./schema";

describe("approve reason", () => {
  const schema = approveReasonSchema(5);

  test("left empty, no reason is sent and the server records its default", () => {
    expect(schema.parse({ reason: "" })).toEqual({ reason: undefined });
    expect(schema.parse({ reason: "   " })).toEqual({ reason: undefined });
  });

  test("a typed reason is trimmed and sent", () => {
    expect(schema.parse({ reason: "  checked in admin " })).toEqual({ reason: "checked in admin" });
  });

  test("a typed reason must meet the server's length", () => {
    expect(schema.safeParse({ reason: "ok" }).success).toBe(false);
    expect(approveReasonSchema(2).safeParse({ reason: "ok" }).success).toBe(true);
  });
});
