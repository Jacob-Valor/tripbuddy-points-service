import { createColumnHelper } from "@tanstack/react-table";
import { DataTable, type features } from "../../../components/DataTable";
import { Points } from "../../../components/MoneyCell";
import { formatVientiane } from "../../../lib/dates";
import { useI18n } from "../../../lib/i18n";
import type { Entry } from "../api";

const col = createColumnHelper<typeof features, Entry>();

export function EntriesTable({ rows, loading }: { rows: Entry[] | undefined; loading: boolean }) {
  const { t } = useI18n();
  const columns = [
    col.accessor("created_at", { header: t("adj.requestedAt"), cell: (c) => formatVientiane(c.getValue() ?? "") }),
    col.accessor("type", { header: t("wallet.type"), cell: (c) => <code>{c.getValue()}</code> }),
    col.accessor("category", { header: t("wallet.category") }),
    col.accessor("amount", {
      header: t("common.points"),
      meta: { align: "right" },
      cell: (c) => <Points value={c.getValue() ?? 0} />,
    }),
    col.accessor("reason", { header: t("ks.reason") }),
    col.accessor("source_id", {
      header: t("wallet.source"),
      cell: (c) => (
        <code className="text-xs">
          {c.row.original.source_type}:{c.getValue()}
        </code>
      ),
    }),
  ];
  return <DataTable label={t("wallet.entries")} columns={columns} data={rows} loading={loading} />;
}
