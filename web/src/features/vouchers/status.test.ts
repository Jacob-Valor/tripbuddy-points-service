import { describe, expect, test } from "bun:test";
import type { Session } from "../auth/session";
import { canRequestRefund, isMaskedCode, offersRefundApprove, ownVoucher, refundExpiresAt, refundsQuery } from "./status";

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

const staff = (subject: string, appUser: string): Session => ({
  accessToken: "t",
  expiresAt: 0,
  refreshToken: "r",
  backendAccess: "b",
  backendRefresh: "br",
  subject,
  appUser,
  permissions: ["bp.approve"],
});

describe("offersRefundApprove", () => {
  const r = { requested_by: "staff-a", user_id: "u_42" };
  test("another staff member may approve", () => {
    expect(offersRefundApprove(r, staff("staff-b", "u_7"))).toBe(true);
    expect(offersRefundApprove(r, staff("staff-b", ""))).toBe(true);
  });
  test("never the requester", () => {
    expect(offersRefundApprove(r, staff("staff-a", ""))).toBe(false);
  });
  test("never the voucher's owner, by app_sub or by sub (SELF_ADJUSTMENT)", () => {
    expect(offersRefundApprove(r, staff("staff-b", "u_42"))).toBe(false);
    expect(offersRefundApprove({ requested_by: "staff-a", user_id: "staff-c" }, staff("staff-c", ""))).toBe(false);
  });
  test("no session, no Approve", () => {
    expect(offersRefundApprove(r, null)).toBe(false);
  });
});

test("ownVoucher: a pass without app_sub matches no voucher by app_sub", () => {
  expect(ownVoucher({ user_id: "" }, staff("staff-b", ""))).toBe(false);
  expect(ownVoucher({ user_id: "u_42" }, staff("staff-b", "u_42"))).toBe(true);
});

test("isMaskedCode: the server's mask, not a real code", () => {
  expect(isMaskedCode("******GHJK")).toBe(true);
  expect(isMaskedCode("ABCDEFGHJK")).toBe(false);
});
