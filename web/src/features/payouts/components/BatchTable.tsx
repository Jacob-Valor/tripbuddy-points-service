import { Link } from "@tanstack/react-router";
import { createColumnHelper } from "@tanstack/react-table";
import { DataTable, type features } from "../../../components/DataTable";
import { formatVientiane } from "../../../lib/dates";
import { formatLAK } from "../../../lib/money";
import { usePayoutsI18n as useI18n } from "../i18n";
import type { Batch } from "../payouts";
import { BatchStatusPill } from "./Pills";

const col = createColumnHelper<typeof features, Batch>();

export function BatchTable({ rows, loading }: { rows: Batch[] | undefined; loading?: boolean }) {
  const { t } = useI18n();
  const columns = [
    col.accessor("period_month", { header: t("pay.month"), cell: (c) => <span className="mono">{c.getValue()}</span> }),
    col.accessor("kind", { header: t("pay.kind"), cell: (c) => t(`pay.kind.${c.getValue()}`) }),
    col.accessor("status", { header: t("pay.status"), cell: (c) => <BatchStatusPill status={c.getValue()} /> }),
    col.accessor("line_count", {
      header: t("pay.lines"),
      meta: { align: "right" },
      cell: (c) => <span className="num">{c.getValue()}</span>,
    }),
    col.accessor("total_lak", {
      header: t("pay.total"),
      meta: { align: "right" },
      cell: (c) => <span className="num font-semibold">{formatLAK(c.getValue())}</span>,
    }),
    col.accessor("requested_by", {
      header: t("adj.requestedBy"),
      cell: (c) => `${c.getValue()} · ${formatVientiane(c.row.original.requested_at)}`,
    }),
    col.display({
      id: "open",
      header: "",
      cell: (c) => (
        <Link to="/payouts/$batchId" params={{ batchId: c.row.original.id }} className="font-semibold underline">
          {t("pay.view")}
        </Link>
      ),
    }),
  ];
  return <DataTable columns={columns} data={rows} rowId={(b) => b.id} loading={loading} label={t("pay.batches")} />;
}
