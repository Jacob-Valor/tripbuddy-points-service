import { Link } from "@tanstack/react-router";
import { createColumnHelper } from "@tanstack/react-table";
import { DataTable, type features } from "../../../components/DataTable";
import { formatLAK } from "../../../lib/money";
import { useFundsI18n as useI18n } from "../../funds/i18n";
import type { Vendor } from "../vendors";

const col = createColumnHelper<typeof features, Vendor>();
const lak = (n: number) => <span className="num">{formatLAK(n)}</span>;

export function VendorTable({ rows, loading }: { rows: Vendor[] | undefined; loading?: boolean }) {
  const { t } = useI18n();
  const columns = [
    col.accessor("vendor_id", {
      header: t("vendors.vendor"),
      cell: (c) => (
        <Link to="/vendors/$vendorId" params={{ vendorId: c.getValue() }} className="mono font-semibold hover:underline">
          {c.getValue()}
        </Link>
      ),
    }),
    col.accessor("balance_lak", {
      header: t("vendors.balance"),
      meta: { align: "right" },
      cell: (c) => <span className="num font-semibold">{formatLAK(c.getValue())}</span>,
    }),
    col.accessor("owed_lak", { header: t("vendors.owed"), meta: { align: "right" }, cell: (c) => lak(c.getValue()) }),
    col.accessor("paid_lak", { header: t("vendors.paid"), meta: { align: "right" }, cell: (c) => lak(c.getValue()) }),
    col.accessor("held_lak", { header: t("vendors.held"), meta: { align: "right" }, cell: (c) => lak(c.getValue()) }),
    col.accessor("open_disputes", { header: t("vendors.openDisputes"), meta: { align: "right" } }),
    col.accessor("pending_payments", { header: t("vendors.pending"), meta: { align: "right" } }),
    col.accessor("last_owed_month", { header: t("vendors.lastMonth"), cell: (c) => c.getValue() ?? "—" }),
  ];
  return <DataTable columns={columns} data={rows} rowId={(v) => v.vendor_id} loading={loading} label={t("nav.vendors")} />;
}
