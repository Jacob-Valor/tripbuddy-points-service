import { createLazyFileRoute, useNavigate } from "@tanstack/react-router";
import { PageHeader } from "../../../components/PageHeader";
import { QueryState } from "../../../components/QueryState";
import { RequirePermission } from "../../../components/RequirePermission";
import { Segmented } from "../../../components/ui/segmented";
import { Skeleton } from "../../../components/ui/skeleton";
import { useCampaigns } from "../../../features/campaigns/api";
import { CampaignTable } from "../../../features/campaigns/components/CampaignTable";
import { NewCampaignDialog } from "../../../features/campaigns/components/NewCampaignDialog";
import { useFundsI18n as useI18n } from "../../../features/funds/i18n";
import { campaignStatusValues } from "../../../lib/api/generated/admin";

export const Route = createLazyFileRoute("/_staff/campaigns/")({ component: Campaigns });

function Campaigns() {
  const { t } = useI18n();
  const { status } = Route.useSearch();
  const navigate = useNavigate({ from: "/campaigns/" });
  const list = useCampaigns(status);
  return (
    <>
      <PageHeader
        title={t("nav.campaigns")}
        subtitle={t("campaigns.help")}
        actions={
          <RequirePermission perm="bp.adjust">
            <NewCampaignDialog />
          </RequirePermission>
        }
      />
      <Segmented
        label={t("ks.state")}
        value={status ?? "all"}
        options={[
          ...campaignStatusValues.map((s) => ({ value: s, label: t(`campaigns.status.${s}`) })),
          { value: "all" as const, label: t("adj.all") },
        ]}
        onChange={(v) => navigate({ search: { status: v === "all" ? undefined : v } })}
      />
      <QueryState query={list} skeleton={<Skeleton className="h-96 w-full rounded-card" />}>
        {(rows) => <CampaignTable rows={rows} />}
      </QueryState>
    </>
  );
}
