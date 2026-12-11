import { createColumnHelper } from "@tanstack/react-table";
import { DataTable, type features } from "../../../components/DataTable";
import { QueryState } from "../../../components/QueryState";
import { Pill } from "../../../components/ui/pill";
import { Skeleton } from "../../../components/ui/skeleton";
import { formatVientiane } from "../../../lib/dates";
import { useI18n } from "../../../lib/i18n";
import { type Alert, SEVERITY_TONE, useAlerts } from "../api";

const col = createColumnHelper<typeof features, Alert>();

// Alerts come from the transaction monitor; acknowledging stays in Telegram (ops/monitor.md).
export function AlertTable() {
  const { t } = useI18n();
  const alerts = useAlerts();
  const columns = [
    col.accessor("opened_at", {
      header: t("alerts.opened"),
      cell: (c) => <span className="whitespace-nowrap">{formatVientiane(c.getValue())}</span>,
    }),
    col.accessor("severity", {
      header: t("alerts.severity"),
      cell: (c) => (
        <Pill tone={SEVERITY_TONE[c.getValue()]} dot={false}>
          {c.getValue()}
        </Pill>
      ),
    }),
    col.accessor("summary", { header: t("alerts.summary"), cell: (c) => <b className="font-semibold">{c.getValue()}</b> }),
    col.accessor("rule", { header: t("alerts.rule"), cell: (c) => <span className="mono text-ink-2">{c.getValue()}</span> }),
    col.accessor("acked_by", { header: t("alerts.acked"), cell: (c) => c.getValue() || "—" }),
    col.accessor("resolved", {
      header: t("ks.state"),
      cell: (c) => (c.getValue() ? <Pill tone="ok">{t("alerts.resolved")}</Pill> : <Pill tone="bad">{t("alerts.open")}</Pill>),
    }),
  ];
  return (
    <QueryState query={alerts} skeleton={<Skeleton className="h-64 w-full rounded-card" />}>
      {(rows) => <DataTable label={t("nav.alerts")} columns={columns} data={rows} rowId={(a) => String(a.id)} />}
    </QueryState>
  );
}
