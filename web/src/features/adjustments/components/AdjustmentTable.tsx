import { Link } from "@tanstack/react-router";
import { createColumnHelper } from "@tanstack/react-table";
import { DataTable, type features } from "../../../components/DataTable";
import { Points } from "../../../components/MoneyCell";
import { formatVientiane } from "../../../lib/dates";
import { useI18n } from "../../../lib/i18n";
import { formatLAK } from "../../../lib/money";
import type { Adjustment } from "../api";
import { StatusBadge } from "./StatusBadge";

const col = createColumnHelper<typeof features, Adjustment>();

export function AdjustmentTable({ rows, loading }: { rows: Adjustment[] | undefined; loading: boolean }) {
  const { t } = useI18n();
  const columns = [
    col.accessor("requested_at", {
      header: t("adj.requestedAt"),
      cell: (c) => (
        <Link
          to="/adjustments/$adjustmentId"
          params={{ adjustmentId: c.row.original.id }}
          className="inline-flex min-h-6 items-center font-semibold whitespace-nowrap hover:underline"
        >
          {formatVientiane(c.getValue())}
        </Link>
      ),
    }),
    col.accessor("user_id", {
      header: t("adj.user"),
      cell: (c) => (
        <Link
          to="/wallets/$userId"
          params={{ userId: c.getValue() }}
          className="mono inline-flex min-h-6 items-center whitespace-nowrap text-ink-2 hover:text-ink hover:underline"
        >
          {c.getValue()}
        </Link>
      ),
    }),
    col.accessor("amount", {
      header: t("common.points"),
      meta: { align: "right" },
      cell: (c) => <AmountCell a={c.row.original} />,
    }),
    col.accessor("reason", { header: t("ks.reason") }),
    col.accessor("requested_by", {
      header: t("adj.requestedBy"),
      cell: (c) => <span className="text-ink-2">{c.getValue()}</span>,
    }),
    col.accessor("status", { header: t("ks.state"), cell: (c) => <StatusBadge status={c.getValue()} /> }),
  ];
  return <DataTable label={t("nav.adjustments")} columns={columns} data={rows} loading={loading} />;
}

// Points for a wallet request; LAK for a creator cash request (intent 0045), labelled with its kind
// and never shown as points.
export function AmountCell({ a }: { a: Pick<Adjustment, "amount" | "target" | "creator_kind"> }) {
  const { t } = useI18n();
  if (a.target !== "creator_cash") return <Points value={a.amount} signed />;
  return (
    <span className="grid justify-items-end">
      <span className="num">{formatLAK(a.amount)}</span>
      <span className="text-xs text-muted">
        {t("adj.creatorCash")} · <span className="mono">{a.creator_kind}</span>
      </span>
    </span>
  );
}
