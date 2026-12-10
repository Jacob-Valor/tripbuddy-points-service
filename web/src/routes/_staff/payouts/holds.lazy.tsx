import { createLazyFileRoute, Link } from "@tanstack/react-router";
import { ChevronLeft } from "lucide-react";
import { PageHeader } from "../../../components/PageHeader";
import { QueryState } from "../../../components/QueryState";
import { RequirePermission } from "../../../components/RequirePermission";
import { Skeleton } from "../../../components/ui/skeleton";
import { useHolds } from "../../../features/payouts/api";
import { HoldTable, PlaceHold, WaitingCard } from "../../../features/payouts/components/Holds";
import { usePayoutsI18n as useI18n } from "../../../features/payouts/i18n";

export const Route = createLazyFileRoute("/_staff/payouts/holds")({ component: Holds });

// Screen 5: open holds and the creators waiting for the identity check.
function Holds() {
  const { t } = useI18n();
  const holds = useHolds();
  return (
    <>
      <Link to="/payouts" className="inline-flex items-center gap-1 text-sm text-muted">
        <ChevronLeft aria-hidden className="size-4" />
        {t("pay.back")}
      </Link>
      <PageHeader
        title={t("pay.holds.title")}
        subtitle={t("pay.holds.help")}
        actions={
          <RequirePermission perm="bp.payout">
            <PlaceHold />
          </RequirePermission>
        }
      />
      <QueryState query={holds} skeleton={<Skeleton className="h-96 w-full rounded-card" />}>
        {(h) => (
          <>
            <HoldTable holds={h.holds} />
            <WaitingCard waiting={h.waiting} />
          </>
        )}
      </QueryState>
    </>
  );
}
