import { Pill } from "../../../components/ui/pill";
import { formatVientiane } from "../../../lib/dates";
import type { Review, ReviewQueue, ReviewStatus } from "../api";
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

// When the item is due for a decision, and a red "Overdue" once that time has passed (server's flag).
export function DueAt({ r }: { r: Pick<Review, "due_at" | "overdue"> }) {
  if (!r.due_at) return <span className="text-muted">—</span>;
  return (
    <span className="inline-flex items-center gap-2 whitespace-nowrap">
      {formatVientiane(r.due_at)}
      {r.overdue && <OverduePill />}
    </span>
  );
}

export function OverduePill() {
  const { t } = useI18n();
  return <Pill tone="bad">{t("rev.overdue")}</Pill>;
}
