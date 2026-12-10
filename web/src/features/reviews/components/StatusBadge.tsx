import { Pill } from "../../../components/ui/pill";
import type { ReviewQueue, ReviewStatus } from "../api";
import { useReviewsI18n as useI18n } from "../i18n";
import { QUEUE_TONES, STATUS_TONES } from "../status";

export function StatusBadge({ status }: { status: ReviewStatus }) {
  const { t } = useI18n();
  return <Pill tone={STATUS_TONES[status]}>{t(`rev.status.${status}`)}</Pill>;
}

export function QueueBadge({ queue }: { queue: ReviewQueue }) {
  const { t } = useI18n();
  return <Pill tone={QUEUE_TONES[queue]}>{t(`rev.queue.${queue}`)}</Pill>;
}
