import type { Tone } from "../../components/ui/pill";
import type { RefundStatus, Voucher, VoucherRefund, VoucherStatus } from "./api";

export const VOUCHER_TONES: Record<VoucherStatus, Tone> = {
  issued: "ok",
  redeemed: "neutral",
  cancelled: "neutral",
  expired: "neutral",
  refused: "bad",
};

export const REFUND_TONES: Record<RefundStatus, Tone> = {
  pending: "warn",
  approved: "ok",
  rejected: "bad",
  expired: "neutral",
  withdrawn: "neutral",
};

// The server's maximum page of refund requests; also the largest count shown as a number.
export const REFUND_LIST_LIMIT = 200;

export function refundsQuery(status: RefundStatus | undefined, voucherId?: number) {
  return {
    queryKey: ["voucher-refunds", { status: status ?? null, voucher: voucherId ?? null }] as const,
    params: { ...(status && { status }), ...(voucherId && { voucher_id: voucherId }), limit: REFUND_LIST_LIMIT },
  };
}

// The instant a pending request stops being decidable (settings.approval_expiry_hours after it was made).
export function refundExpiresAt(r: Pick<VoucherRefund, "requested_at">, hours: number): string {
  return new Date(Date.parse(r.requested_at) + hours * 3_600_000).toISOString();
}

// Support may ask for a refusal refund only while the voucher is issued and has no open request;
// the server checks both again (VOUCHER_CLOSED, REFUND_ALREADY_REQUESTED).
export function canRequestRefund(v: Pick<Voucher, "status">, requests: Pick<VoucherRefund, "status">[]): boolean {
  return v.status === "issued" && !requests.some((r) => r.status === "pending" || r.status === "approved");
}
