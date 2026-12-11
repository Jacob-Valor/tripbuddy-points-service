import { createColumnHelper } from "@tanstack/react-table";
import { DataTable, type features } from "../../../components/DataTable";
import { Points } from "../../../components/MoneyCell";
import { formatVientiane } from "../../../lib/dates";
import type { Voucher } from "../api";
import { useVoucherI18n as useI18n } from "../i18n";
import { VoucherStatusBadge } from "./Badges";
import { VendorLink, VoucherLink } from "./Links";

const col = createColumnHelper<typeof features, Voucher>();

export function VoucherTable({ rows }: { rows: Voucher[] }) {
  const { t } = useI18n();
  const columns = [
    col.accessor("id", { header: t("vch.id"), cell: (c) => <VoucherLink id={c.getValue()} /> }),
    col.accessor("issued_at", { header: t("vch.issuedAt"), cell: (c) => formatVientiane(c.getValue()) }),
    col.accessor("vendor_id", { header: t("vch.vendor"), cell: (c) => <VendorLink id={c.getValue()} /> }),
    col.accessor("reward_id", { header: t("vch.reward"), cell: (c) => <span className="mono text-ink-2">{c.getValue()}</span> }),
    col.accessor("cost_points", {
      header: t("vch.cost"),
      meta: { align: "right" },
      cell: (c) => <Points value={c.getValue()} />,
    }),
    col.accessor("status", { header: t("ks.state"), cell: (c) => <VoucherStatusBadge status={c.getValue()} /> }),
  ];
  return <DataTable label={t("nav.vouchers")} columns={columns} data={rows} rowId={(v) => String(v.id)} />;
}
