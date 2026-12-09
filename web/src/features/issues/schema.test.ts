import { describe, expect, test } from "bun:test";
import { lakLine, NEW_SPONSOR, newIssueSchema, targetsFor } from "./schema";

// What /me says (the Go values at the time of writing).
const settings = { issue_max_amount: 10_000_000, min_reason_len: 5, sponsor_point_lak: 12 };
const schema = newIssueSchema(settings);
const base = {
  kind: "issue" as const,
  account: "budget:content",
  sponsor: "",
  from: "",
  amount: "1000",
  reason: "December budget",
};

describe("new issue request form", () => {
  test("an issue into a budget comes from nowhere", () => {
    expect(schema.parse(base)).toEqual({ kind: "issue", account_id: "budget:content", amount: 1000, reason: "December budget" });
  });

  test("a first purchase names a new sponsor id with the server's pattern", () => {
    const ok = schema.parse({ ...base, account: NEW_SPONSOR, sponsor: "s_cola-1" });
    expect(ok.account_id).toBe("sponsor:s_cola-1");
    for (const sponsor of ["", "has space", "a:b", "x".repeat(65)]) {
      expect(schema.safeParse({ ...base, account: NEW_SPONSOR, sponsor }).success).toBe(false);
    }
  });

  test("a top-up always takes from the reserve, into a category budget", () => {
    expect(schema.parse({ ...base, kind: "reserve_topup", from: "budget:habit" }).from_account).toBe("budget:reserve");
    expect(schema.safeParse({ ...base, kind: "reserve_topup", account: "budget:reserve" }).success).toBe(false);
    expect(schema.safeParse({ ...base, kind: "reserve_topup", account: "sponsor:s_cola" }).success).toBe(false);
  });

  test("a reclass moves one category budget into another budget", () => {
    expect(schema.parse({ ...base, kind: "reclass", from: "budget:habit", account: "budget:reserve" }).from_account).toBe(
      "budget:habit",
    );
    expect(schema.safeParse({ ...base, kind: "reclass", from: "budget:reserve" }).success).toBe(false);
    expect(schema.safeParse({ ...base, kind: "reclass", from: "budget:content" }).success).toBe(false);
  });

  test("a refund takes from an existing sponsor account only", () => {
    expect(schema.parse({ ...base, kind: "refund", account: "sponsor:s_cola" }).amount).toBe(1000);
    expect(schema.safeParse({ ...base, kind: "refund" }).success).toBe(false);
    expect(schema.safeParse({ ...base, kind: "refund", account: NEW_SPONSOR, sponsor: "s_new" }).success).toBe(false);
  });

  test("amount is a whole number from 1 to the server's cap; the server stores the sign", () => {
    expect(schema.safeParse({ ...base, amount: "10000000" }).success).toBe(true);
    for (const amount of ["0", "-5", "1.5", "", "10000001", "1e3"]) {
      expect(schema.safeParse({ ...base, amount }).success).toBe(false);
    }
  });

  test("reason has the server's minimum length", () => {
    expect(schema.safeParse({ ...base, reason: " abc " }).success).toBe(false);
  });
});

describe("LAK line", () => {
  test("sponsor rows show amount × sponsor_point_lak; budgets none", () => {
    expect(lakLine("issue", "sponsor:s_cola", 1000, settings)).toEqual({ label: "pays", lak: 12_000 });
    expect(lakLine("refund", "sponsor:s_cola", 2000, settings)).toEqual({ label: "refund", lak: 24_000 });
    expect(lakLine("issue", "budget:content", 1000, settings)).toBeNull();
    expect(lakLine("issue", "sponsor:s_cola", 0, settings)).toBeNull();
  });
});

test("the account select offers only what each kind may target", () => {
  const accounts = ["budget:reserve", "budget:content", "budget:habit", "sponsor:s_cola"].map((id) => ({ id }));
  expect(targetsFor("refund", accounts)).toEqual(["sponsor:s_cola"]);
  expect(targetsFor("reserve_topup", accounts)).toEqual(["budget:content", "budget:habit"]);
  expect(targetsFor("reclass", accounts, "budget:habit")).toEqual(["budget:reserve", "budget:content"]);
  expect(targetsFor("issue", accounts)).toHaveLength(4);
});
