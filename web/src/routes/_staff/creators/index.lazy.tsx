import { createLazyFileRoute, useNavigate } from "@tanstack/react-router";
import { PageHeader } from "../../../components/PageHeader";
import { QueryState } from "../../../components/QueryState";
import { RequirePermission } from "../../../components/RequirePermission";
import { Segmented } from "../../../components/ui/segmented";
import { Skeleton } from "../../../components/ui/skeleton";
import { CreatorCashCloses } from "../../../features/creator-cash/components/CreatorCashCloses";
import { CreatorDisputes } from "../../../features/creator-disputes/components/CreatorDisputes";
import { useCreators } from "../../../features/creators/api";
import { CreatorTable } from "../../../features/creators/components/CreatorTable";
import { useCreatorsI18n as useI18n } from "../../../features/creators/i18n";
import { creatorBasisValues } from "../../../lib/api/generated/admin";

export const Route = createLazyFileRoute("/_staff/creators/")({ component: Creators });

function Creators() {
  const { t } = useI18n();
  const search = Route.useSearch();
  const navigate = useNavigate({ from: "/creators/" });
  const list = useCreators(search);
  return (
    <>
      <PageHeader title={t("nav.creators")} subtitle={t("creators.help")} />
      <div className="flex flex-wrap gap-3">
        <Segmented
          label={t("creators.filterBasis")}
          value={search.basis ?? "all"}
          options={[
            ...creatorBasisValues.map((b) => ({ value: b, label: t(`creators.basis.${b}`) })),
            { value: "all" as const, label: t("adj.all") },
          ]}
          onChange={(v) => navigate({ search: (s) => ({ ...s, basis: v === "all" ? undefined : v }) })}
        />
        <Segmented
          label={t("creators.filterPayout")}
          value={search.payout_ready ?? "all"}
          options={[
            { value: "true" as const, label: t("creators.payout.true") },
            { value: "false" as const, label: t("creators.payout.false") },
            { value: "all" as const, label: t("adj.all") },
          ]}
          onChange={(v) => navigate({ search: (s) => ({ ...s, payout_ready: v === "all" ? undefined : v }) })}
        />
      </div>
      <QueryState query={list} skeleton={<Skeleton className="h-96 w-full rounded-card" />}>
        {(rows) => <CreatorTable rows={rows} />}
      </QueryState>
      <CreatorDisputes />
      <RequirePermission perm="bp.report">
        <CreatorCashCloses />
      </RequirePermission>
    </>
  );
}
