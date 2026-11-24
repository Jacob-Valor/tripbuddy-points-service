import { Pill } from "../../../components/ui/pill";
import { useI18n } from "../../../lib/i18n";
import type { Adjustment } from "../api";

export function StatusBadge({ status }: { status: Adjustment["status"] }) {
  const { t } = useI18n();
  const tone = status === "approved" ? "ok" : status === "rejected" ? "bad" : "warn";
  return <Pill tone={tone}>{t(`adj.status.${status}`)}</Pill>;
}
