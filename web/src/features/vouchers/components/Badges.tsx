import { Pill } from "../../../components/ui/pill";
import type { RefundStatus, VoucherStatus } from "../api";
import { useVoucherI18n as useI18n } from "../i18n";
import { REFUND_TONES, VOUCHER_TONES } from "../status";

export function VoucherStatusBadge({ status }: { status: VoucherStatus }) {
  const { t } = useI18n();
  return <Pill tone={VOUCHER_TONES[status]}>{t(`vch.status.${status}`)}</Pill>;
}

export function RefundStatusBadge({ status }: { status: RefundStatus }) {
  const { t } = useI18n();
  return <Pill tone={REFUND_TONES[status]}>{t(`adj.status.${status}`)}</Pill>;
}
