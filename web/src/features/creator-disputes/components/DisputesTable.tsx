import { createColumnHelper } from "@tanstack/react-table";
import { DataTable, type features } from "../../../components/DataTable";
import { Pill } from "../../../components/ui/pill";
import { formatVientiane } from "../../../lib/dates";
import type { CreatorDispute } from "../api";
import { STATUS_TONES } from "../disputes";
import { useDisputesI18n as useI18n } from "../i18n";

const col = createColumnHelper<typeof features, CreatorDispute>();

export function DisputeStatusPill({ d }: { d: Pick<CreatorDispute, "status" | "overdue"> }) {
  const { t } = useI18n();
  return (
    <span className="inline-flex gap-1">
      <Pill tone={STATUS_TONES[d.status]}>{t(`disp.status.${d.status}`)}</Pill>
      {d.overdue && <Pill tone="bad">{t("disp.overdue")}</Pill>}
    </span>
  );
}

// Req. 15: rows come sorted by the nearer due time (byNearerDue).
export function DisputesTable({ rows, onOpen }: { rows: CreatorDispute[]; onOpen: (id: string) => void }) {
  const { t } = useI18n();
  const columns = [
    col.accessor("user_id", {
      header: t("disp.creator"),
      cell: (c) => (
        <button
          type="button"
          onClick={() => onOpen(c.row.original.id)}
          className="mono inline-flex min-h-6 cursor-pointer items-center font-semibold hover:underline"
        >
          {c.getValue()}
        </button>
      ),
    }),
    col.accessor("period_month", { header: t("disp.month"), cell: (c) => <span className="mono">{c.getValue()}</span> }),
    col.accessor("channel", { header: t("disp.channel"), cell: (c) => t(`disp.channel.${c.getValue()}`) }),
    col.accessor("received_at", { header: t("disp.received"), cell: (c) => formatVientiane(c.getValue()) }),
    col.accessor("late", {
      header: t("disp.late"),
      cell: (c) => (c.getValue() ? <Pill tone="warn">{t("disp.late")}</Pill> : "—"),
    }),
    col.accessor("first_answer_due", { header: t("disp.firstAnswerDue"), cell: (c) => formatVientiane(c.getValue()) }),
    col.accessor("resolve_due", { header: t("disp.resolveDue"), cell: (c) => formatVientiane(c.getValue()) }),
    col.display({ id: "status", header: t("disp.status"), cell: (c) => <DisputeStatusPill d={c.row.original} /> }),
  ];
  return <DataTable label={t("disp.list")} columns={columns} data={rows} rowId={(d) => d.id} />;
}
