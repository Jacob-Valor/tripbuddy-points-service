import { Link } from "@tanstack/react-router";
import type { ReactNode } from "react";
import { QueryState } from "../../../components/QueryState";
import { Card } from "../../../components/ui/card";
import { Pill } from "../../../components/ui/pill";
import { Skeleton } from "../../../components/ui/skeleton";
import { formatVientiane } from "../../../lib/dates";
import { formatLAK } from "../../../lib/money";
import { useDispute } from "../api";
import { useDisputesI18n as useI18n } from "../i18n";
import { DisputeActions } from "./DisputeActions";
import { DisputeStatusPill } from "./DisputesTable";

const lak = (n: number | null | undefined) => (n === null || n === undefined ? "—" : <span className="num">{formatLAK(n)}</span>);

// Req. 15: the claim, the creator's statement for the month (LAK, never points), the correction
// request and the audit trail.
export function DisputeDetail({ id }: { id: string }) {
  const { t } = useI18n();
  const q = useDispute(id);
  return (
    <QueryState query={q} skeleton={<Skeleton className="h-72 w-full rounded-card" />}>
      {(d) => (
        <>
          <div className="flex flex-wrap items-center justify-between gap-3">
            <h3 className="m-0 flex flex-wrap items-center gap-3 text-base font-semibold">
              {t("disp.detail")} <span className="mono">{d.user_id}</span> · {d.period_month} <DisputeStatusPill d={d} />
              <span className="text-sm font-normal text-muted">
                {t(`disp.channel.${d.channel}`)} · {t("disp.received")} {formatVientiane(d.received_at)}
              </span>
            </h3>
            <DisputeActions d={d} />
          </div>
          <div className="grid items-start gap-4 lg:grid-cols-2">
            <Card className="grid gap-3">
              <h2 className="m-0 text-lg font-semibold">{t("disp.claim")}</h2>
              <p className="m-0 whitespace-pre-wrap">{d.summary}</p>
              <dl className="m-0 grid gap-x-6 gap-y-2 sm:grid-cols-[12rem_minmax(0,1fr)]">
                <Fact k={t("disp.claimed")}>{lak(d.claimed_lak)}</Fact>
                <Fact k={t("disp.late")}>{d.late ? t("disp.late") : "—"}</Fact>
                <Fact k={t("disp.firstAnswerDue")}>{formatVientiane(d.first_answer_due)}</Fact>
                <Fact k={t("disp.resolveDue")}>{formatVientiane(d.resolve_due)}</Fact>
                {d.resolved_at && (
                  <Fact k={t("disp.resolved")}>
                    {d.resolved_by} · {formatVientiane(d.resolved_at)} — {d.decision_reason}
                  </Fact>
                )}
                {d.pay_by && <Fact k={t("disp.payBy")}>{formatVientiane(d.pay_by)}</Fact>}
              </dl>
            </Card>
            <Card className="grid gap-3">
              <h2 className="m-0 text-lg font-semibold">{t("disp.statement")}</h2>
              <dl className="m-0 grid gap-x-6 gap-y-2 sm:grid-cols-[14rem_minmax(0,1fr)]">
                <Fact k={t("disp.estimate")}>{lak(d.statement.estimate_lak)}</Fact>
                <Fact k={t("disp.monthClose")}>
                  {d.statement.month_close_lak === null ? t("disp.notClosed") : lak(d.statement.month_close_lak)}
                </Fact>
                <Fact k={t("disp.final")}>
                  {d.statement.final_lak === null ? t("disp.notClosed") : lak(d.statement.final_lak)}
                </Fact>
                <Fact k={t("disp.topup")}>{lak(d.statement.guarantee_topup_lak)}</Fact>
                <Fact k={t("disp.corrections")}>{lak(d.statement.corrections_lak)}</Fact>
                <Fact k={t("disp.owed")}>{lak(d.statement.owed_lak)}</Fact>
              </dl>
            </Card>
            <Card className="grid gap-3">
              <h2 className="m-0 text-lg font-semibold">{t("disp.request")}</h2>
              {d.request ? (
                <p className="m-0 flex flex-wrap items-center gap-2">
                  <Link
                    to="/adjustments/$adjustmentId"
                    params={{ adjustmentId: d.request.id }}
                    className="num font-semibold underline underline-offset-4"
                  >
                    {formatLAK(d.request.amount)}
                  </Link>
                  <Pill tone="neutral">{d.request.status}</Pill>
                  <span className="text-sm text-muted">{d.request.reason}</span>
                </p>
              ) : (
                <p className="m-0 text-sm text-muted">{t("disp.noRequest")}</p>
              )}
            </Card>
            <Card className="grid gap-3">
              <h2 className="m-0 text-lg font-semibold">{t("disp.trail")}</h2>
              <ol className="m-0 grid gap-2 pl-5 text-sm">
                {d.audit.map((a) => (
                  <li key={`${a.at}-${a.action}`}>
                    <span className="mono">{a.action}</span> · {a.actor} · {formatVientiane(a.at)} — {a.reason}
                  </li>
                ))}
              </ol>
            </Card>
          </div>
        </>
      )}
    </QueryState>
  );
}

function Fact({ k, children }: { k: string; children: ReactNode }) {
  return (
    <div className="contents">
      <dt className="text-sm text-muted">{k}</dt>
      <dd className="m-0 text-base">{children}</dd>
    </div>
  );
}
