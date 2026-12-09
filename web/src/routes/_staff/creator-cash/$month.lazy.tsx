import { createLazyFileRoute, Link } from "@tanstack/react-router";
import { ChevronLeft } from "lucide-react";
import type { ReactNode } from "react";
import { PageHeader } from "../../../components/PageHeader";
import { QueryState } from "../../../components/QueryState";
import { Card } from "../../../components/ui/card";
import { Skeleton } from "../../../components/ui/skeleton";
import { useCreatorCashClose } from "../../../features/creator-cash/api";
import { LinesTable } from "../../../features/creator-cash/components/CreatorCashTables";
import { factorPercent } from "../../../features/creator-cash/creatorCash";
import { useCreatorCashI18n as useI18n } from "../../../features/creator-cash/i18n";
import { formatVientiane } from "../../../lib/dates";
import { formatLAK } from "../../../lib/money";

export const Route = createLazyFileRoute("/_staff/creator-cash/$month")({ component: ClosePage });

// One closed month (bp.report): budget, cap, rates, factor, totals and one line per creator.
function ClosePage() {
  const { t } = useI18n();
  const { month } = Route.useParams();
  const q = useCreatorCashClose(month);
  return (
    <>
      <Link to="/creator-cash" className="inline-flex items-center gap-1 text-sm text-ink-2 hover:text-ink [&_svg]:size-4">
        <ChevronLeft aria-hidden />
        {t("nav.creatorCash")}
      </Link>
      <QueryState query={q} skeleton={<Skeleton className="h-72 w-full rounded-card" />}>
        {(c) => (
          <>
            <PageHeader
              title={<span className="mono">{c.month}</span>}
              subtitle={`${t("cash.finished")} ${formatVientiane(c.finished_at)}`}
            />
            <Card>
              <dl className="m-0 grid gap-x-6 gap-y-3 sm:grid-cols-[12rem_minmax(0,1fr)]">
                <Fact k={t("cash.budget")}>{formatLAK(c.budget_lak)}</Fact>
                <Fact k={t("cash.cap")}>{formatLAK(c.cap_lak)}</Fact>
                <Fact k={t("cash.factor")}>
                  {factorPercent(c.factor_num, c.factor_den)} ({c.factor_num}/{c.factor_den}) · {t("cash.floorRatio")}{" "}
                  {c.floor_ratio_num}/{c.floor_ratio_den}
                </Fact>
                <Fact k={t("cash.rates")}>
                  {t("cash.rateLine", {
                    reel: c.reel_rate_lak,
                    reelFloor: c.reel_floor_lak,
                    photo: c.photo_rate_lak,
                    photoFloor: c.photo_floor_lak,
                  })}
                </Fact>
                <Fact k={t("cash.full")}>{formatLAK(c.full_lak)}</Fact>
                <Fact k={t("cash.capped")}>{formatLAK(c.capped_lak)}</Fact>
                <Fact k={t("cash.cut")}>{formatLAK(c.cut_lak)}</Fact>
                <Fact k={t("cash.held")}>{formatLAK(c.held_lak)}</Fact>
                <Fact k={t("cash.final")}>{formatLAK(c.final_lak)}</Fact>
              </dl>
            </Card>
            <LinesTable rows={c.lines} />
          </>
        )}
      </QueryState>
    </>
  );
}

function Fact({ k, children }: { k: string; children: ReactNode }) {
  return (
    <div className="contents">
      <dt className="text-sm text-muted">{k}</dt>
      <dd className="num m-0 text-base">{children}</dd>
    </div>
  );
}
