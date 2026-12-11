import { createColumnHelper } from "@tanstack/react-table";
import { DataTable, type features } from "../../../components/DataTable";
import { formatLAK } from "../../../lib/money";
import { usePayoutsI18n as useI18n } from "../i18n";
import type { Batch, Line } from "../payouts";
import { LineFlags, LineStatusPill } from "./Pills";
import { RecordButtons } from "./RecordButtons";

const col = createColumnHelper<typeof features, Line>();

// The lines of a batch, or of a build preview (no batch: no status, no record).
export function LineTable({ lines, batch, held }: { lines: Line[]; batch?: Batch; held?: ReadonlySet<string> }) {
  const { t } = useI18n();
  const columns = [
    col.accessor("user_id", { header: t("pay.creator"), cell: (c) => <code>{c.getValue()}</code> }),
    col.accessor("bank", { header: t("pay.bank"), cell: (c) => `${c.getValue()} ····${c.row.original.account_last4}` }),
    col.accessor("gross_lak", {
      header: t("pay.gross"),
      meta: { align: "right" },
      cell: (c) => <span className="num">{formatLAK(c.getValue())}</span>,
    }),
    col.accessor("net_lak", {
      header: t("pay.net"),
      meta: { align: "right" },
      cell: (c) => <span className="num font-semibold">{formatLAK(c.getValue())}</span>,
    }),
    col.display({ id: "flags", header: t("pay.flags"), cell: (c) => <LineFlags line={c.row.original} /> }),
    ...(batch
      ? [
          col.display({
            id: "status",
            header: t("pay.status"),
            cell: (c) => (
              <span className="grid gap-1">
                <LineStatusPill line={c.row.original} />
                {c.row.original.bank_reference && <code className="text-xs">{c.row.original.bank_reference}</code>}
              </span>
            ),
          }),
          col.display({
            id: "record",
            header: "",
            cell: (c) => <RecordButtons batch={batch} line={c.row.original} held={held?.has(c.row.original.user_id) ?? false} />,
          }),
        ]
      : []),
  ];
  return <DataTable columns={columns} data={lines} rowId={(l) => `${l.batch_id}:${l.user_id}`} label={t("pay.lines")} />;
}
