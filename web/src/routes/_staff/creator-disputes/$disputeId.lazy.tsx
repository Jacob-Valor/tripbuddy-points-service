import { createLazyFileRoute, Link } from "@tanstack/react-router";
import { ChevronLeft } from "lucide-react";
import type { ReactNode } from "react";
import { PageHeader } from "../../../components/PageHeader";
import { QueryState } from "../../../components/QueryState";
import { Card } from "../../../components/ui/card";
import { Skeleton } from "../../../components/ui/skeleton";
import { StatusBadge } from "../../../features/adjustments/components/StatusBadge";
import { useDispute } from "../../../features/creator-disputes/api";
import { DisputeActions } from "../../../features/creator-disputes/components/DisputeActions";
import { DisputeStatusPill } from "../../../features/creator-disputes/components/DisputesTable";
import { useDisputesI18n as useI18n } from "../../../features/creator-disputes/i18n";
import { formatVientiane } from "../../../lib/dates";
import { formatLAK } from "../../../lib/money";

export const Route = createLazyFileRoute("/_staff/creator-disputes/$disputeId")({ component: DisputePage });

const lak = (n: number | null | undefined) => (n === null || n === undefined ? "—" : <span className="num">{formatLAK(n)}</span>);

// Req. 15: the claim, the creator's statement for the month (LAK, never points), the correction
// request and the audit trail.
function DisputePage() {
  const { t } = useI18n();
  const { disputeId } = Route.useParams();
  const q = useDispute(disputeId);
  return (
    <>
      <Link to="/creator-disputes" className="inline-flex items-center gap-1 text-sm text-ink-2 hover:text-ink [&_svg]:size-4">
        <ChevronLeft aria-hidden />
        {t("nav.creatorDisputes")}
      </Link>
      <QueryState query={q} skeleton={<Skeleton className="h-72 w-full rounded-card" />}>
        {(d) => (
          <>
            <PageHeader
              title={
                <span className="flex flex-wrap items-center gap-3">
                  {t("disp.detail")} <span className="mono">{d.user_id}</span> · {d.period_month} <DisputeStatusPill d={d} />
                </span>
              }
              subtitle={`${t(`disp.channel.${d.channel}`)} · ${t("disp.received")} ${formatVientiane(d.received_at)}`}
              actions={<DisputeActions d={d} />}
            />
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
                    <StatusBadge status={d.request.status} />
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
    </>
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
