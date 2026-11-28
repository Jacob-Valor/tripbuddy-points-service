import { createFileRoute } from "@tanstack/react-router";
import { PageHeader } from "../../components/PageHeader";
import { OverviewCards } from "../../features/overview/components/OverviewCards";
import { useI18n } from "../../lib/i18n";

export const Route = createFileRoute("/_staff/")({ component: Overview });

function Overview() {
  const { t } = useI18n();
  return (
    <>
      <PageHeader title={t("nav.overview")} />
      <OverviewCards />
    </>
  );
}
