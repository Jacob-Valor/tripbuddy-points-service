import { type ReactNode, useState } from "react";
import { QueryState } from "../../../components/QueryState";
import { Card } from "../../../components/ui/card";
import { Skeleton } from "../../../components/ui/skeleton";
import { formatVientiane } from "../../../lib/dates";
import { formatLAK } from "../../../lib/money";
import { useCreatorCashClose, useCreatorCashCloses, useOpenHolds } from "../api";
import { factorPercent } from "../creatorCash";
import { useCreatorCashI18n as useI18n } from "../i18n";
import { ClosesTable, HoldsTable, LinesTable } from "./CreatorCashTables";

// Creator cash for Finance (intent 0042 req. 20, bp.report): every closed month, one month's run
// row and lines, and the open holds. It is a section of the creators page, loaded with it, so the
// first screen carries no route, nav entry or text of its own. Release and Cancel come with intent
// 0045's creator cash requests.
export function CreatorCashCloses() {
  const { t } = useI18n();
  const closes = useCreatorCashCloses();
  const holds = useOpenHolds();
  const [open, setOpen] = useState<string>();
  return (
    <section className="grid gap-3" aria-label={t("cash.creator")}>
      <h2 className="m-0 text-lg font-semibold">{t("cash.creator")}</h2>
      <p className="m-0 text-sm text-muted">{t("cash.help")}</p>
      <h3 className="m-0 text-base font-semibold">{t("cash.closes")}</h3>
      <QueryState query={closes} skeleton={<Skeleton className="h-48 w-full rounded-card" />}>
        {(rows) =>
          rows.length === 0 ? (
            <p className="m-0 text-sm text-muted">{t("cash.noCloses")}</p>
          ) : (
            <ClosesTable rows={rows} onOpen={setOpen} />
          )
        }
      </QueryState>
      {open && <CloseDetail month={open} />}
      <h3 className="m-0 text-base font-semibold">{t("cash.holds")}</h3>
      <p className="m-0 text-sm text-muted">{t("cash.holdsHelp")}</p>
      <QueryState query={holds} skeleton={<Skeleton className="h-32 w-full rounded-card" />}>
        {(rows) =>
          rows.length === 0 ? <p className="m-0 text-sm text-muted">{t("cash.noHolds")}</p> : <HoldsTable rows={rows} />
        }
      </QueryState>
    </section>
  );
}

// One closed month: budget, cap, rates, factor, totals and one line per creator.
function CloseDetail({ month }: { month: string }) {
  const { t } = useI18n();
  const q = useCreatorCashClose(month);
  return (
    <QueryState query={q} skeleton={<Skeleton className="h-72 w-full rounded-card" />}>
      {(c) => (
        <>
          <h3 className="m-0 text-base font-semibold">
            <span className="mono">{c.month}</span>
            <span className="text-sm font-normal text-muted">
              {" "}
              · {t("cash.finished")} {formatVientiane(c.finished_at)}
            </span>
          </h3>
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
