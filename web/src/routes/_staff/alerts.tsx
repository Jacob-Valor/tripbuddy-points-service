import { createFileRoute } from "@tanstack/react-router";
import { PageHeader } from "../../components/PageHeader";
import { AlertTable } from "../../features/alerts/components/AlertTable";
import { useI18n } from "../../lib/i18n";

export const Route = createFileRoute("/_staff/alerts")({ component: Alerts });

function Alerts() {
  const { t } = useI18n();
  return (
    <>
      <PageHeader title={t("nav.alerts")} />
      <AlertTable />
    </>
  );
}
