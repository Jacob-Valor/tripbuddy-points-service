import { createColumnHelper } from "@tanstack/react-table";
import { DataTable, type features } from "../../../components/DataTable";
import { Pill } from "../../../components/ui/pill";
import { formatVientiane } from "../../../lib/dates";
import { formatLAK } from "../../../lib/money";
import type { VoucherScan } from "../api";
import { useVoucherI18n as useI18n } from "../i18n";

const col = createColumnHelper<typeof features, VoucherScan>();

// Every stored scan, oldest first: received_at is the server's time and decides the order; the
// phone's scanned_at is recorded only.
export function ScanTable({ rows }: { rows: VoucherScan[] }) {
  const { t } = useI18n();
  const columns = [
    col.accessor("received_at", { header: t("vch.scan.received"), cell: (c) => formatVientiane(c.getValue()) }),
    col.accessor("result", {
      header: t("vch.scan.result"),
      cell: (c) => <Pill tone={c.getValue() === "redeemed" ? "ok" : "neutral"}>{t(`vch.scan.${c.getValue()}`)}</Pill>,
    }),
    col.accessor("staff_user_id", { header: t("vch.scan.staff"), cell: (c) => <span className="mono">{c.getValue()}</span> }),
    col.accessor("bill_amount_lak", {
      header: t("vch.bill"),
      meta: { align: "right" },
      cell: (c) => <span className="num">{c.getValue() == null ? "—" : formatLAK(c.getValue() ?? 0)}</span>,
    }),
    col.accessor("device_id", {
      header: t("vch.scan.device"),
      cell: (c) => <span className="mono text-ink-2">{c.getValue() || "—"}</span>,
    }),
  ];
  return <DataTable label={t("vch.scans")} columns={columns} data={rows} rowId={(s) => String(s.scan_id)} />;
}
