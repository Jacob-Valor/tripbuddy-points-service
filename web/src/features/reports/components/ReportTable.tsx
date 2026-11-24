import { createColumnHelper } from "@tanstack/react-table";
import { Download } from "lucide-react";
import { toast } from "sonner";
import { DataTable, type features } from "../../../components/DataTable";
import { Points } from "../../../components/MoneyCell";
import { QueryState } from "../../../components/QueryState";
import { Button } from "../../../components/ui/button";
import { Pill } from "../../../components/ui/pill";
import { Skeleton } from "../../../components/ui/skeleton";
import { ApiError } from "../../../lib/api/errors";
import { formatVientiane } from "../../../lib/dates";
import { useI18n } from "../../../lib/i18n";
import { downloadReport, type ReportRun, useReports } from "../api";

const col = createColumnHelper<typeof features, ReportRun>();

// Runs are made by the monthly job (ops/report.md); this screen only lists and downloads them.
export function ReportTable() {
  const { t } = useI18n();
  const reports = useReports();
  const columns = [
    col.accessor("month", { header: t("reports.month"), cell: (c) => <b className="num font-semibold">{c.getValue()}</b> }),
    col.accessor("closing", {
      header: t("reports.closing"),
      meta: { align: "right" },
      cell: (c) => <Points value={c.getValue() ?? 0} />,
    }),
    col.accessor("difference", {
      header: t("reports.difference"),
      cell: (c) => (c.getValue() === 0 ? <Pill tone="ok">0</Pill> : <Pill tone="bad">{c.getValue()}</Pill>),
    }),
    col.accessor("growth_alert", {
      header: t("reports.growth"),
      cell: (c) => (c.getValue() ? <Pill tone="bad">!</Pill> : "—"),
    }),
    col.accessor("created_at", {
      header: t("reports.made"),
      cell: (c) => <span className="whitespace-nowrap">{formatVientiane(c.getValue() ?? "")}</span>,
    }),
    col.accessor("sha256", {
      header: "sha256",
      cell: (c) => <span className="mono text-xs text-ink-2">{c.getValue()?.slice(0, 12)}…</span>,
    }),
    col.display({
      id: "download",
      header: "",
      cell: (c) => (
        <Button
          size="sm"
          onClick={() =>
            downloadReport(c.row.original.month ?? "").catch((e) =>
              toast.error(e instanceof ApiError ? `${e.code}: ${e.message}` : String(e)),
            )
          }
        >
          <Download aria-hidden />
          {t("reports.download")}
        </Button>
      ),
    }),
  ];
  return (
    <QueryState query={reports} skeleton={<Skeleton className="h-48 w-full rounded-card" />}>
      {(rows) => <DataTable label={t("nav.reports")} columns={columns} data={rows} />}
    </QueryState>
  );
}
