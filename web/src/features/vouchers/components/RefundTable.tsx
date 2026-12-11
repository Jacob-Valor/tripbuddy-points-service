import { Link } from "@tanstack/react-router";
import { createColumnHelper } from "@tanstack/react-table";
import { DataTable, type features } from "../../../components/DataTable";
import { Points } from "../../../components/MoneyCell";
import { formatVientiane } from "../../../lib/dates";
import type { VoucherRefund } from "../api";
import { useVoucherI18n as useI18n } from "../i18n";
import { RefundStatusBadge } from "./Badges";
import { UserLink, VendorLink, VoucherLink } from "./Links";

const col = createColumnHelper<typeof features, VoucherRefund>();

// A request opens its voucher's page, where the decision buttons are.
export function RefundTable({ rows }: { rows: VoucherRefund[] }) {
  const { t } = useI18n();
  const columns = [
    col.accessor("requested_at", {
      header: t("adj.requestedAt"),
      cell: (c) => (
        <Link
          to="/vouchers/$voucherId"
          params={{ voucherId: String(c.row.original.voucher_id) }}
          className="inline-flex min-h-6 items-center font-semibold whitespace-nowrap hover:underline"
        >
          {formatVientiane(c.getValue())}
        </Link>
      ),
    }),
    col.accessor("voucher_id", { header: t("vch.detail"), cell: (c) => <VoucherLink id={c.getValue()} /> }),
    col.accessor("user_id", { header: t("vch.owner"), cell: (c) => <UserLink id={c.getValue()} /> }),
    col.accessor("vendor_id", { header: t("vch.vendor"), cell: (c) => <VendorLink id={c.getValue()} /> }),
    col.accessor("cost_points", {
      header: t("common.points"),
      meta: { align: "right" },
      cell: (c) => <Points value={c.getValue()} />,
    }),
    col.accessor("reason", { header: t("ks.reason"), cell: (c) => <span className="text-ink-2">{c.getValue()}</span> }),
    col.accessor("requested_by", {
      header: t("adj.requestedBy"),
      cell: (c) => <span className="text-ink-2">{c.getValue()}</span>,
    }),
    col.accessor("status", { header: t("ks.state"), cell: (c) => <RefundStatusBadge status={c.getValue()} /> }),
  ];
  return <DataTable label={t("vch.queue")} columns={columns} data={rows} rowId={(r) => r.id} />;
}
