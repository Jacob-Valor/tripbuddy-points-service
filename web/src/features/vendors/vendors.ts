import { z } from "zod";
import type { components } from "../../lib/api/generated/admin";
import { vendorPaymentKindValues } from "../../lib/api/generated/admin";
import { reasonSchema } from "../../lib/reason";
import type { Settings } from "../auth/me";

export type Vendor = components["schemas"]["Vendor"];
export type VendorStatement = components["schemas"]["VendorStatement"];
export type VendorPayment = components["schemas"]["VendorPaymentRequest"];
export type VendorPaymentKind = components["schemas"]["VendorPaymentKind"];
export type VendorPaymentStatus = components["schemas"]["VendorPaymentStatus"];
export type VendorDispute = components["schemas"]["VendorDispute"];

// The server's vendor id grammar (payable.VendorIDPattern) and the largest LAK amount it accepts.
export const VENDOR_ID = /^[A-Za-z0-9_-]{1,64}$/;
export const MAX_PAYMENT_LAK = 10_000_000_000;

// closing = opening + owed + paid (negative) + refunded. The server's numbers are the source; a
// non-zero gap is shown as an error, never corrected.
export function vendorStatementGap(
  s: Pick<VendorStatement, "opening_lak" | "owed_lak" | "paid_lak" | "refunded_lak" | "closing_lak">,
): number {
  return s.closing_lak - (s.opening_lak + s.owed_lak + s.paid_lak + s.refunded_lak);
}

// The statement's dates are Lao days ("2026-12-10"); today is compared as a Lao day too.
export function laoToday(now: Date): string {
  return new Date(now.getTime() + 7 * 3_600_000).toISOString().slice(0, 10);
}

// Where the statement stands in the Spec §5.2 calendar: waiting for the [3rd], open for mistakes
// until the [7th], to be paid by the [10th], then overdue while anything is still payable.
export type Stage = "not_ready" | "disputes" | "to_pay" | "overdue" | "settled";
export function statementStage(
  s: Pick<VendorStatement, "ready" | "disputes_by" | "pay_by" | "payable_now_lak">,
  now: Date,
): Stage {
  if (!s.ready) return "not_ready";
  if (s.payable_now_lak <= 0) return "settled";
  const today = laoToday(now);
  if (today <= s.disputes_by) return "disputes";
  return today <= s.pay_by ? "to_pay" : "overdue";
}

export type PaymentBody = {
  kind: VendorPaymentKind;
  vendor_id: string;
  month: string;
  amount_lak: number;
  bank_reference: string;
  reason: string;
};
export type PaymentInput = { kind: VendorPaymentKind; amount: string; bank_reference: string; reason: string };

// The form for one statement (vendor and month fixed). `max` is what a payment may take now
// (payable_now_lak); a refund is checked by the server against what was paid.
export function paymentSchema(s: Pick<Settings, "min_reason_len">, vendor: string, month: string, max: number) {
  return z
    .object({
      kind: z.enum(vendorPaymentKindValues as [VendorPaymentKind, ...VendorPaymentKind[]]),
      amount: z
        .string()
        .trim()
        .regex(/^\d+$/)
        .transform(Number)
        .refine((n) => Number.isSafeInteger(n) && n >= 1 && n <= MAX_PAYMENT_LAK),
      bank_reference: z.string().trim().min(1).max(128),
      reason: reasonSchema(s.min_reason_len),
    })
    .transform((v, ctx): PaymentBody => {
      if (v.kind === "payment" && v.amount > max) {
        ctx.addIssue({ code: "custom", path: ["amount"], message: "amount" });
        return z.NEVER;
      }
      return { kind: v.kind, vendor_id: vendor, month, amount_lak: v.amount, bank_reference: v.bank_reference, reason: v.reason };
    });
}
