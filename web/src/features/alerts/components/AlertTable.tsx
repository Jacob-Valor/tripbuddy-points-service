import { createColumnHelper } from "@tanstack/react-table";
import { DataTable, type features } from "../../../components/DataTable";
import { Badge } from "../../../components/ui/badge";
import { formatVientiane } from "../../../lib/dates";
import { useI18n } from "../../../lib/i18n";
import { type Alert, useAlerts } from "../api";

const col = createColumnHelper<typeof features, Alert>();

// Alerts come from the transaction monitor; acknowledging stays in Telegram (ops/monitor.md).
export function AlertTable() {
  const { t } = useI18n();
  const alerts = useAlerts();
  const columns = [
    col.accessor("opened_at", { header: t("alerts.opened"), cell: (c) => formatVientiane(c.getValue() ?? "") }),
    col.accessor("severity", {
      header: t("alerts.severity"),
      cell: (c) => <Badge tone={c.getValue() === "P1" ? "danger" : "warn"}>{c.getValue()}</Badge>,
    }),
    col.accessor("rule", { header: t("alerts.rule"), cell: (c) => <code>{c.getValue()}</code> }),
    col.accessor("summary", { header: t("alerts.summary") }),
    col.accessor("acked_by", { header: t("alerts.acked"), cell: (c) => c.getValue() || "—" }),
    col.accessor("resolved", {
      header: t("ks.state"),
      cell: (c) =>
        c.getValue() ? <Badge tone="ok">{t("alerts.resolved")}</Badge> : <Badge tone="danger">{t("alerts.open")}</Badge>,
    }),
  ];
  return <DataTable label={t("nav.alerts")} columns={columns} data={alerts.data} loading={alerts.isPending} />;
}
