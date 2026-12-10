import { createLazyFileRoute, Link, useNavigate } from "@tanstack/react-router";
import { PageHeader } from "../../../components/PageHeader";
import { QueryState } from "../../../components/QueryState";
import { RequirePermission } from "../../../components/RequirePermission";
import { buttonClass } from "../../../components/ui/button";
import { Skeleton } from "../../../components/ui/skeleton";
import { useBatches } from "../../../features/payouts/api";
import { BatchTable } from "../../../features/payouts/components/BatchTable";
import { BuildBatch } from "../../../features/payouts/components/BuildBatch";
import { usePayoutsI18n as useI18n } from "../../../features/payouts/i18n";

export const Route = createLazyFileRoute("/_staff/payouts/")({ component: Payouts });

// Creator payout (intent 0043): build a batch, then every batch, newest first.
function Payouts() {
  const { t } = useI18n();
  const navigate = useNavigate();
  const batches = useBatches();
  return (
    <>
      <PageHeader
        title={t("nav.payouts")}
        subtitle={t("pay.help")}
        actions={
          <Link to="/payouts/holds" className={buttonClass()}>
            {t("pay.holdsLink")}
          </Link>
        }
      />
      <RequirePermission perm="bp.payout">
        <BuildBatch onBuilt={(id) => navigate({ to: "/payouts/$batchId", params: { batchId: id } })} />
      </RequirePermission>
      <QueryState query={batches} skeleton={<Skeleton className="h-64 w-full rounded-card" />}>
        {(rows) => <BatchTable rows={rows} />}
      </QueryState>
    </>
  );
}
