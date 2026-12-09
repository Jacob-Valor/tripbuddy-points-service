import { createLazyFileRoute } from "@tanstack/react-router";
import { PageHeader } from "../../../components/PageHeader";
import { QueryState } from "../../../components/QueryState";
import { Skeleton } from "../../../components/ui/skeleton";
import { useCreatorCashCloses, useOpenHolds } from "../../../features/creator-cash/api";
import { ClosesTable, HoldsTable } from "../../../features/creator-cash/components/CreatorCashTables";
import { useCreatorCashI18n as useI18n } from "../../../features/creator-cash/i18n";

export const Route = createLazyFileRoute("/_staff/creator-cash/")({ component: CreatorCash });

// Intent 0042 req. 20 (bp.report): every closed month and the open holds. Release and Cancel come
// with intent 0045's creator cash requests.
function CreatorCash() {
  const { t } = useI18n();
  const closes = useCreatorCashCloses();
  const holds = useOpenHolds();
  return (
    <>
      <PageHeader title={t("nav.creatorCash")} subtitle={t("cash.help")} />
      <h2 className="m-0 text-lg font-semibold">{t("cash.closes")}</h2>
      <QueryState query={closes} skeleton={<Skeleton className="h-48 w-full rounded-card" />}>
        {(rows) =>
          rows.length === 0 ? <p className="m-0 text-sm text-muted">{t("cash.noCloses")}</p> : <ClosesTable rows={rows} />
        }
      </QueryState>
      <h2 className="m-0 text-lg font-semibold">{t("cash.holds")}</h2>
      <p className="m-0 text-sm text-muted">{t("cash.holdsHelp")}</p>
      <QueryState query={holds} skeleton={<Skeleton className="h-32 w-full rounded-card" />}>
        {(rows) =>
          rows.length === 0 ? <p className="m-0 text-sm text-muted">{t("cash.noHolds")}</p> : <HoldsTable rows={rows} />
        }
      </QueryState>
    </>
  );
}
