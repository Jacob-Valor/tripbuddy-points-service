import { createColumnHelper } from "@tanstack/react-table";
import { DataTable, type features } from "../../../components/DataTable";
import { Points } from "../../../components/MoneyCell";
import { Pill } from "../../../components/ui/pill";
import { formatVientiane } from "../../../lib/dates";
import { useI18n } from "../../../lib/i18n";
import type { Entry } from "../api";

const col = createColumnHelper<typeof features, Entry>();

export function EntriesTable({ rows }: { rows: Entry[] }) {
  const { t } = useI18n();
  const columns = [
    col.accessor("created_at", {
      header: t("adj.requestedAt"),
      cell: (c) => <span className="whitespace-nowrap">{formatVientiane(c.getValue() ?? "")}</span>,
    }),
    col.accessor("type", {
      header: t("wallet.type"),
      cell: (c) => (
        <Pill tone="neutral" dot={false}>
          {c.getValue()}
        </Pill>
      ),
    }),
    col.accessor("amount", {
      header: t("common.points"),
      meta: { align: "right" },
      cell: (c) => <Points value={c.getValue() ?? 0} signed />,
    }),
    col.accessor("reason", { header: t("ks.reason"), cell: (c) => c.getValue() || "—" }),
    col.accessor("rule_key", {
      header: t("wallet.source"),
      cell: (c) => (
        <span className="mono text-xs text-ink-2 [overflow-wrap:anywhere]">
          {c.getValue() || `${c.row.original.source_type}:${c.row.original.source_id}`}
        </span>
      ),
    }),
  ];
  return <DataTable label={t("wallet.entries")} columns={columns} data={rows} />;
}
