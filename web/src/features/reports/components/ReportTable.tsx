import { createColumnHelper } from "@tanstack/react-table";
import { toast } from "sonner";
import { DataTable, type features } from "../../../components/DataTable";
import { Points } from "../../../components/MoneyCell";
import { Badge } from "../../../components/ui/badge";
import { Button } from "../../../components/ui/button";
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
    col.accessor("month", { header: t("reports.month") }),
    col.accessor("closing", {
      header: t("reports.closing"),
      meta: { align: "right" },
      cell: (c) => <Points value={c.getValue() ?? 0} />,
    }),
    col.accessor("difference", {
      header: t("reports.difference"),
      cell: (c) => (c.getValue() === 0 ? <Badge tone="ok">0</Badge> : <Badge tone="danger">{c.getValue()}</Badge>),
    }),
    col.accessor("growth_alert", {
      header: t("reports.growth"),
      cell: (c) => (c.getValue() ? <Badge tone="danger">!</Badge> : "—"),
    }),
    col.accessor("created_at", { header: t("reports.made"), cell: (c) => formatVientiane(c.getValue() ?? "") }),
    col.accessor("sha256", { header: "sha256", cell: (c) => <code className="text-xs">{c.getValue()?.slice(0, 12)}…</code> }),
    col.display({
      id: "download",
      header: "",
      cell: (c) => (
        <Button
          variant="outline"
          onClick={() =>
            downloadReport(c.row.original.month ?? "").catch((e) =>
              toast.error(e instanceof ApiError ? `${e.code}: ${e.message}` : String(e)),
            )
          }
        >
          {t("reports.download")}
        </Button>
      ),
    }),
  ];
  return <DataTable label={t("nav.reports")} columns={columns} data={reports.data} loading={reports.isPending} />;
}
