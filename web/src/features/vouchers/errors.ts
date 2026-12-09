import { ApiError, errorText } from "../../lib/api/errors";
import type { VoucherTranslate } from "./i18n";

// The two refusals about the voucher itself get the screen's own words; the rest (SAME_APPROVER,
// ADJUSTMENT_EXPIRED, step-up and MFA) the usual text.
export function refundErrorText(e: unknown, t: VoucherTranslate): string {
  if (e instanceof ApiError && e.code === "VOUCHER_CLOSED") return t("vch.refund.voucherClosed");
  if (e instanceof ApiError && e.code === "REFUND_ALREADY_REQUESTED") return t("vch.refund.alreadyRequested");
  return errorText(e, t);
}
