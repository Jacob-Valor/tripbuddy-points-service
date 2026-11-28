import { createFileRoute } from "@tanstack/react-router";
import { PageHeader } from "../../components/PageHeader";
import { KillSwitchTable } from "../../features/kill-switches/components/KillSwitchTable";
import { useI18n } from "../../lib/i18n";

export const Route = createFileRoute("/_staff/kill-switches")({ component: KillSwitches });

function KillSwitches() {
  const { t } = useI18n();
  return (
    <>
      <PageHeader title={t("nav.killSwitches")} subtitle={t("ks.help")} />
      <KillSwitchTable />
    </>
  );
}
