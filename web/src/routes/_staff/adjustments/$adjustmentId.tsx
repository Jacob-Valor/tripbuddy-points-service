import { createFileRoute, Link } from "@tanstack/react-router";
import { ChevronLeft } from "lucide-react";
import type { ReactNode } from "react";
import { Lak, Points } from "../../../components/MoneyCell";
import { PageHeader } from "../../../components/PageHeader";
import { QueryState } from "../../../components/QueryState";
import { Card } from "../../../components/ui/card";
import { Skeleton } from "../../../components/ui/skeleton";
import { useAdjustment } from "../../../features/adjustments/api";
import { DecisionButtons } from "../../../features/adjustments/components/DecisionButtons";
import { StatusBadge } from "../../../features/adjustments/components/StatusBadge";
import { expiresAt } from "../../../features/adjustments/status";
import { useSettings } from "../../../features/auth/me";
import { formatVientiane } from "../../../lib/dates";
import { useI18n } from "../../../lib/i18n";
import { formatLAK } from "../../../lib/money";

export const Route = createFileRoute("/_staff/adjustments/$adjustmentId")({ component: AdjustmentDetail });

function AdjustmentDetail() {
  const { t } = useI18n();
  const { adjustmentId } = Route.useParams();
  const q = useAdjustment(adjustmentId);
  const settings = useSettings();
  return (
    <>
      <Link to="/adjustments" className="inline-flex items-center gap-1 text-sm text-ink-2 hover:text-ink [&_svg]:size-4">
        <ChevronLeft aria-hidden />
        {t("nav.adjustments")}
      </Link>
      <QueryState query={q} skeleton={<Skeleton className="h-72 w-full rounded-card" />}>
        {(a) => (
          <>
            <PageHeader
              title={
                <span className="flex flex-wrap items-center gap-3">
                  {t("adj.detail")} <StatusBadge status={a.status} />
                </span>
              }
              subtitle={`${t("adj.requestedBy")} ${a.requested_by} · ${formatVientiane(a.requested_at)}`}
              actions={<DecisionButtons a={a} />}
            />
            <div className="grid items-start gap-4 lg:grid-cols-[minmax(0,1fr)_20rem]">
              <Card className="grid gap-5">
                <div className="grid gap-1">
                  {a.target === "creator_cash" ? (
                    <>
                      <span className="text-sm text-muted">
                        {t("adj.creatorCash")} · <span className="mono">{a.creator_kind}</span>
                      </span>
                      <span className="num text-3xl font-bold">{formatLAK(a.amount)}</span>
                    </>
                  ) : (
                    <>
                      <span className="text-sm text-muted">{t("common.points")}</span>
                      <span className="flex flex-wrap items-baseline gap-x-3">
                        <Points value={a.amount} signed className="text-3xl font-bold" />
                        <Lak points={a.amount} className="text-base text-muted" />
                      </span>
                    </>
                  )}
                  {a.needs_approval && <span className="text-sm font-semibold text-orange">{t("adj.needsSecond")}</span>}
                </div>
                <dl className="m-0 grid gap-x-6 gap-y-3 sm:grid-cols-[10rem_minmax(0,1fr)]">
                  <Fact k={t("adj.user")}>
                    <Link
                      to="/wallets/$userId"
                      params={{ userId: a.user_id }}
                      className="mono [overflow-wrap:anywhere] underline underline-offset-4"
                    >
                      {a.user_id}
                    </Link>
                  </Fact>
                  <Fact k={t("ks.reason")}>{a.reason}</Fact>
                  <Fact k={t("adj.secondPerson")}>{a.needs_approval ? t("adj.yes") : t("adj.no")}</Fact>
                  <Fact k={t("adj.entry")}>{a.entry_id ? <span className="mono">#{a.entry_id}</span> : "—"}</Fact>
                  {a.creator_entry_id && (
                    <Fact k={t("adj.creatorEntry")}>
                      <span className="mono">#{a.creator_entry_id}</span>
                    </Fact>
                  )}
                  {a.dispute_id && (
                    <Fact k={t("adj.dispute")}>
                      <Link
                        to="/creator-disputes/$disputeId"
                        params={{ disputeId: a.dispute_id }}
                        className="mono underline underline-offset-4"
                      >
                        {a.dispute_id}
                      </Link>
                    </Fact>
                  )}
                  {a.hold_id !== undefined && (
                    <Fact k={t("adj.hold")}>
                      <Link to="/creator-cash" className="mono underline underline-offset-4">
                        #{a.hold_id}
                      </Link>
                    </Fact>
                  )}
                </dl>
              </Card>
              <Card className="grid gap-3">
                <h2 className="m-0 text-lg font-semibold">{t("adj.decision")}</h2>
                {a.decided_by ? (
                  <dl className="m-0 grid gap-3">
                    <Fact k={t("adj.decidedBy")}>
                      {a.decided_by} · {formatVientiane(a.decided_at ?? "")}
                    </Fact>
                    <Fact k={t("adj.decisionReason")}>{a.decision_reason || "—"}</Fact>
                  </dl>
                ) : (
                  <div className="grid gap-1 text-sm text-muted">
                    <p className="m-0">{t("adj.undecided")}</p>
                    {settings && (
                      <p className="m-0">
                        {t("adj.expiresAt", { when: formatVientiane(expiresAt(a, settings.approval_expiry_hours)) })}
                      </p>
                    )}
                  </div>
                )}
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
