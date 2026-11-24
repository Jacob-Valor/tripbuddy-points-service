import { createFileRoute } from "@tanstack/react-router";
import { PageHeader } from "../../components/PageHeader";
import { ReportTable } from "../../features/reports/components/ReportTable";
import { useI18n } from "../../lib/i18n";

export const Route = createFileRoute("/_staff/reports")({ component: Reports });

function Reports() {
  const { t } = useI18n();
  return (
    <>
      <PageHeader title={t("nav.reports")} />
      <p className="mb-4 max-w-3xl text-sm text-muted">{t("reports.help")}</p>
      <ReportTable />
    </>
  );
}
