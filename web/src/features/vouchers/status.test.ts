import { describe, expect, test } from "bun:test";
import { canRequestRefund, refundExpiresAt, refundsQuery } from "./status";

describe("refundsQuery", () => {
  test("names its filters in the key and the server's maximum page", () => {
    expect(refundsQuery("pending")).toEqual({
      queryKey: ["voucher-refunds", { status: "pending", voucher: null }],
      params: { status: "pending", limit: 200 },
    });
    expect(refundsQuery(undefined, 42)).toEqual({
      queryKey: ["voucher-refunds", { status: null, voucher: 42 }],
      params: { voucher_id: 42, limit: 200 },
    });
  });
});

test("refundExpiresAt adds the approval window", () => {
  expect(refundExpiresAt({ requested_at: "2026-12-09T01:00:00Z" }, 72)).toBe("2026-12-12T01:00:00.000Z");
});

describe("canRequestRefund", () => {
  test("only an issued voucher with no open or approved request", () => {
    expect(canRequestRefund({ status: "issued" }, [])).toBe(true);
    expect(canRequestRefund({ status: "issued" }, [{ status: "rejected" }, { status: "expired" }, { status: "withdrawn" }])).toBe(
      true,
    );
    expect(canRequestRefund({ status: "issued" }, [{ status: "pending" }])).toBe(false);
    expect(canRequestRefund({ status: "refused" }, [{ status: "approved" }])).toBe(false);
    for (const status of ["redeemed", "cancelled", "expired"] as const) expect(canRequestRefund({ status }, [])).toBe(false);
  });
});
