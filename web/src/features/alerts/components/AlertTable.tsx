import { createColumnHelper } from "@tanstack/react-table";
import { DataTable, type features } from "../../../components/DataTable";
import { Pill } from "../../../components/ui/pill";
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
      cell: (c) => <Pill tone={c.getValue() === "P1" ? "bad" : "warn"}>{c.getValue()}</Pill>,
    }),
    col.accessor("rule", { header: t("alerts.rule"), cell: (c) => <code>{c.getValue()}</code> }),
    col.accessor("summary", { header: t("alerts.summary") }),
    col.accessor("acked_by", { header: t("alerts.acked"), cell: (c) => c.getValue() || "—" }),
    col.accessor("resolved", {
      header: t("ks.state"),
      cell: (c) => (c.getValue() ? <Pill tone="ok">{t("alerts.resolved")}</Pill> : <Pill tone="bad">{t("alerts.open")}</Pill>),
    }),
  ];
  return <DataTable label={t("nav.alerts")} columns={columns} data={alerts.data} loading={alerts.isPending} />;
}
