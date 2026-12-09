import { useState } from "react";
import { QueryState } from "../../../components/QueryState";
import { Card } from "../../../components/ui/card";
import { Input, Label } from "../../../components/ui/input";
import { Skeleton } from "../../../components/ui/skeleton";
import { formatLAK } from "../../../lib/money";
import { useCreatorCash } from "../api";
import { laoMonth, monthOr } from "../creatorCash";
import { useCreatorCashI18n as useI18n } from "../i18n";
import { DaysTable, HoldsTable } from "./CreatorCashTables";

// One creator's month on the creator page (intent 0042 req. 20, bp.read): the days, the estimate
// and, once the month is closed, the final amounts and holds.
export function CreatorCashSection({ userId }: { userId: string }) {
  const { t } = useI18n();
  const [month, setMonth] = useState(() => laoMonth(Date.now()));
  const q = useCreatorCash(userId, month);
  return (
    <section className="grid gap-3" aria-label={t("cash.creator")}>
      <div className="flex flex-wrap items-end justify-between gap-3">
        <h2 className="m-0 text-lg font-semibold">{t("cash.creator")}</h2>
        <Label>
          {t("cash.pickMonth")}
          <Input type="month" value={month} onChange={(e) => setMonth((m) => monthOr(e.target.value, m))} />
        </Label>
      </div>
      <QueryState query={q} skeleton={<Skeleton className="h-48 w-full rounded-card" />}>
        {(c) => (
          <>
            <Card className="grid gap-2">
              <p className="m-0 text-base">
                {t("cash.estimateCapped")}: <span className="num font-semibold">{formatLAK(c.estimate_capped_lak)}</span>
                <span className="text-sm text-muted">
                  {" "}
                  · {t("cash.estimate")} {formatLAK(c.estimate_lak)}
                </span>
              </p>
              {c.final_lak != null ? (
                <p className="m-0 text-sm">
                  {t("cash.final")} <span className="num font-semibold">{formatLAK(c.final_lak)}</span> · {t("cash.full")}{" "}
                  <span className="num">{formatLAK(c.full_lak ?? 0)}</span> · {t("cash.held")}{" "}
                  <span className="num">{formatLAK(c.held_lak ?? 0)}</span> · {t("cash.overCap")}{" "}
                  <span className="num">{formatLAK(c.over_cap_lak ?? 0)}</span>
                </p>
              ) : (
                !c.closed && <p className="m-0 text-sm text-muted">{t("cash.notClosed")}</p>
              )}
            </Card>
            {c.days.length === 0 ? <p className="m-0 text-sm text-muted">{t("cash.noDays")}</p> : <DaysTable rows={c.days} />}
            {c.holds.length > 0 && <HoldsTable rows={c.holds} withUser={false} />}
          </>
        )}
      </QueryState>
    </section>
  );
}
