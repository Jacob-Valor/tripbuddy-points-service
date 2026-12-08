import { createLazyFileRoute, Link } from "@tanstack/react-router";
import { ChevronLeft } from "lucide-react";
import type { ReactNode } from "react";
import { Points } from "../../../components/MoneyCell";
import { PageHeader } from "../../../components/PageHeader";
import { QueryState } from "../../../components/QueryState";
import { Card } from "../../../components/ui/card";
import { Skeleton } from "../../../components/ui/skeleton";
import { useSettings } from "../../../features/auth/me";
import { useFundsI18n as useI18n } from "../../../features/funds/i18n";
import { useIssue } from "../../../features/issues/api";
import { IssueDecisionButtons } from "../../../features/issues/components/IssueDecisionButtons";
import { AccountLink } from "../../../features/issues/components/IssueTable";
import { IssueStatusBadge, KindBadge } from "../../../features/issues/components/KindBadge";
import { issueExpiresAt } from "../../../features/issues/status";
import { formatVientiane } from "../../../lib/dates";
import { formatLAK } from "../../../lib/money";

export const Route = createLazyFileRoute("/_staff/issues/$issueId")({ component: IssueDetail });

function IssueDetail() {
  const { t } = useI18n();
  const { issueId } = Route.useParams();
  const q = useIssue(issueId);
  const settings = useSettings();
  return (
    <>
      <Link to="/issues" className="inline-flex items-center gap-1 text-sm text-ink-2 hover:text-ink [&_svg]:size-4">
        <ChevronLeft aria-hidden />
        {t("nav.issues")}
      </Link>
      <QueryState query={q} skeleton={<Skeleton className="h-72 w-full rounded-card" />}>
        {(i) => (
          <>
            <PageHeader
              title={
                <span className="flex flex-wrap items-center gap-3">
                  {t("issues.detail")} <IssueStatusBadge status={i.status} />
                </span>
              }
              subtitle={`${t("adj.requestedBy")} ${i.requested_by} · ${formatVientiane(i.created_at)}`}
              actions={<IssueDecisionButtons i={i} />}
            />
            <div className="grid items-start gap-4 lg:grid-cols-[minmax(0,1fr)_20rem]">
              <Card className="grid gap-5">
                <div className="grid gap-1">
                  <span className="text-sm text-muted">{t("common.points")}</span>
                  <span className="flex flex-wrap items-baseline gap-x-3">
                    <Points value={i.amount} signed className="text-3xl font-bold" />
                    {i.lak_paid > 0 && (
                      <span className="num text-base text-muted">
                        {t(i.kind === "refund" ? "issues.refundToSponsor" : "issues.sponsorPays")}: {formatLAK(i.lak_paid)}
                      </span>
                    )}
                  </span>
                </div>
                <dl className="m-0 grid gap-x-6 gap-y-3 sm:grid-cols-[10rem_minmax(0,1fr)]">
                  <Fact k={t("issues.kindLabel")}>
                    <KindBadge kind={i.kind} />
                  </Fact>
                  {i.from_account && (
                    <Fact k={t("issues.from")}>
                      <AccountLink id={i.from_account} />
                    </Fact>
                  )}
                  <Fact k={t("issues.to")}>
                    <AccountLink id={i.account_id} />
                  </Fact>
                  <Fact k={t("ks.reason")}>{i.reason}</Fact>
                </dl>
              </Card>
              <Card className="grid gap-3">
                <h2 className="m-0 text-lg font-semibold">{t("adj.decision")}</h2>
                {i.decided_by ? (
                  <dl className="m-0 grid gap-3">
                    <Fact k={t("adj.decidedBy")}>
                      {i.decided_by} · {formatVientiane(i.decided_at ?? "")}
                    </Fact>
                    <Fact k={t("adj.decisionReason")}>{i.decision_reason || "—"}</Fact>
                  </dl>
                ) : (
                  <div className="grid gap-1 text-sm text-muted">
                    <p className="m-0">{t("adj.undecided")}</p>
                    {settings && (
                      <p className="m-0">
                        {t("adj.expiresAt", { when: formatVientiane(issueExpiresAt(i, settings.approval_expiry_hours)) })}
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
