import { createColumnHelper } from "@tanstack/react-table";
import { DataTable, type features } from "../../../components/DataTable";
import { formatVientiane } from "../../../lib/dates";
import { formatLAK } from "../../../lib/money";
import { useFundsI18n as useI18n } from "../../funds/i18n";
import type { VendorPayment } from "../vendors";
import { PaymentDecisionButtons, type PaymentPick } from "./PaymentDecisionButtons";
import { PaymentStatusBadge } from "./VendorBadges";

const col = createColumnHelper<typeof features, VendorPayment>();

// onPick opens the decision dialog, which the screen renders outside the table (PaymentDecisionDialog).
export function PaymentTable({
  rows,
  loading,
  label,
  onPick,
}: {
  rows: VendorPayment[] | undefined;
  loading?: boolean;
  label: string;
  onPick: (pick: PaymentPick) => void;
}) {
  const { t } = useI18n();
  const columns = [
    col.accessor("vendor_id", { header: t("vendors.vendor"), cell: (c) => <code>{c.getValue()}</code> }),
    col.accessor("month", { header: t("vendors.forMonth") }),
    col.accessor("kind", { header: t("vendors.kindLabel"), cell: (c) => t(`vendors.kind.${c.getValue()}`) }),
    col.accessor("amount_lak", {
      header: "LAK",
      meta: { align: "right" },
      cell: (c) => <span className="num font-semibold">{formatLAK(c.getValue())}</span>,
    }),
    col.accessor("bank_reference", { header: t("vendors.bankRef"), cell: (c) => <code>{c.getValue()}</code> }),
    col.accessor("requested_by", {
      header: t("adj.requestedBy"),
      cell: (c) => `${c.getValue()} · ${formatVientiane(c.row.original.created_at)}`,
    }),
    col.accessor("status", { header: "", cell: (c) => <PaymentStatusBadge status={c.getValue()} /> }),
    col.display({ id: "decide", header: "", cell: (c) => <PaymentDecisionButtons p={c.row.original} onPick={onPick} /> }),
  ];
  return <DataTable columns={columns} data={rows} rowId={(p) => p.id} loading={loading} label={label} />;
}
