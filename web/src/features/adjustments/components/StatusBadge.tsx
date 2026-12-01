import { Pill } from "../../../components/ui/pill";
import { useI18n } from "../../../lib/i18n";
import type { AdjustmentStatus } from "../api";
import { STATUS_TONES } from "../status";

export function StatusBadge({ status }: { status: AdjustmentStatus }) {
  const { t } = useI18n();
  return <Pill tone={STATUS_TONES[status]}>{t(`adj.status.${status}`)}</Pill>;
}
