import { Pill, type Tone } from "../../../components/ui/pill";
import { useI18n } from "../../../lib/i18n";
import type { AdjustmentStatus } from "../api";

// One tone for each status of the contract: a status it adds fails to compile here.
const TONES: Record<AdjustmentStatus, Tone> = { pending: "warn", approved: "ok", rejected: "bad" };

export function StatusBadge({ status }: { status: AdjustmentStatus }) {
  const { t } = useI18n();
  return <Pill tone={TONES[status]}>{t(`adj.status.${status}`)}</Pill>;
}
