import { createLazyFileRoute, Link } from "@tanstack/react-router";
import { ChevronLeft } from "lucide-react";
import type { ReactNode } from "react";
import { Points } from "../../../components/MoneyCell";
import { PageHeader } from "../../../components/PageHeader";
import { QueryState } from "../../../components/QueryState";
import { RequirePermission } from "../../../components/RequirePermission";
import { Card } from "../../../components/ui/card";
import { Skeleton } from "../../../components/ui/skeleton";
import { sponsorId } from "../../../features/accounts/accounts";
import { useSettings } from "../../../features/auth/me";
import { useCampaign } from "../../../features/campaigns/api";
import { CampaignStatusBadge } from "../../../features/campaigns/components/CampaignTable";
import { EndCampaignDialog } from "../../../features/campaigns/components/EndCampaignDialog";
import { useFundsI18n as useI18n } from "../../../features/funds/i18n";
import { AccountLink, IssueTable } from "../../../features/issues/components/IssueTable";
import { formatVientiane } from "../../../lib/dates";
import { formatPoints } from "../../../lib/money";

export const Route = createLazyFileRoute("/_staff/campaigns/$campaignId")({ component: CampaignPage });

function CampaignPage() {
  const { t } = useI18n();
  const { campaignId } = Route.useParams();
  const q = useCampaign(campaignId);
  const settings = useSettings();
  return (
    <>
      <Link to="/campaigns" className="inline-flex items-center gap-1 text-sm text-ink-2 hover:text-ink [&_svg]:size-4">
        <ChevronLeft aria-hidden />
        {t("nav.campaigns")}
      </Link>
      <QueryState query={q} skeleton={<Skeleton className="h-72 w-full rounded-card" />}>
        {(c) => (
          <>
            <PageHeader
              title={
                <span className="flex flex-wrap items-center gap-3">
                  {t("campaigns.detail")} <span className="mono">{c.activity}</span> <CampaignStatusBadge status={c.status} />
                </span>
              }
              subtitle={`${c.created_by} · ${formatVientiane(c.created_at)}`}
              actions={
                settings && (
                  <RequirePermission perm="bp.adjust">
                    <EndCampaignDialog c={c} maxAmount={settings.issue_max_amount} />
                  </RequirePermission>
                )
              }
            />
            <Card className="grid gap-5">
              <div className="grid gap-1">
                <span className="text-sm text-muted">{t("campaigns.sponsorBalance")}</span>
                <Points value={c.sponsor_balance} className="text-3xl font-bold" />
              </div>
              <dl className="m-0 grid gap-x-6 gap-y-3 sm:grid-cols-[12rem_minmax(0,1fr)]">
                <Fact k={t("campaigns.sponsor")}>
                  <AccountLink id={c.sponsor_account} />
                </Fact>
                <Fact k={t("campaigns.quota")}>{formatPoints(c.quota_per_user_day)}</Fact>
                {c.points_per_action !== undefined && (
                  <Fact k={t("campaigns.pointsPerAction")}>{formatPoints(c.points_per_action)}</Fact>
                )}
                <Fact k={t("campaigns.paid")}>
                  {t("campaigns.paidLine", { n: formatPoints(c.summary.paid_points), u: c.summary.paid_users })}
                </Fact>
                <Fact k={t("campaigns.refused")}>
                  {Object.entries(c.summary.refused)
                    .map(([outcome, n]) => `${outcome}: ${n}`)
                    .join(", ") || "—"}
                </Fact>
                <Fact k={t("campaigns.starts")}>{formatVientiane(c.starts_at)}</Fact>
                <Fact k={t("campaigns.ends")}>{formatVientiane(c.ends_at)}</Fact>
                {c.ended_by && (
                  <Fact k={t("campaigns.endedBy")}>
                    {c.ended_by} · {formatVientiane(c.ended_at ?? "")} — {c.end_reason}
                  </Fact>
                )}
                <RequirePermission perm="bp.kill_switch">
                  <Fact k={t("nav.killSwitches")}>
                    <Link to="/kill-switches" className="mono underline underline-offset-4">
                      game.sponsor.{sponsorId(c.sponsor_account)}
                    </Link>
                  </Fact>
                </RequirePermission>
              </dl>
            </Card>
            <h2 className="m-0 text-lg font-semibold">{t("campaigns.refunds")}</h2>
            {c.refunds.length > 0 ? (
              <IssueTable rows={c.refunds} />
            ) : (
              <p className="m-0 text-sm text-muted">{t("campaigns.noRefunds")}</p>
            )}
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
