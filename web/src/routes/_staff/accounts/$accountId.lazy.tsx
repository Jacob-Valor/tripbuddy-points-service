import { createLazyFileRoute, Link } from "@tanstack/react-router";
import { ChevronLeft } from "lucide-react";
import { Points } from "../../../components/MoneyCell";
import { PageHeader } from "../../../components/PageHeader";
import { QueryState } from "../../../components/QueryState";
import { RequirePermission } from "../../../components/RequirePermission";
import { Card } from "../../../components/ui/card";
import { Skeleton } from "../../../components/ui/skeleton";
import { sliceGap } from "../../../features/accounts/accounts";
import { useAccount } from "../../../features/accounts/api";
import { SliceBar } from "../../../features/accounts/components/SliceBar";
import { useCampaigns } from "../../../features/campaigns/api";
import { useFundsI18n as useI18n } from "../../../features/funds/i18n";
import { useIssues } from "../../../features/issues/api";
import { IssueTable } from "../../../features/issues/components/IssueTable";
import { NewIssueDialog } from "../../../features/issues/components/NewIssueDialog";
import { formatPoints } from "../../../lib/money";

export const Route = createLazyFileRoute("/_staff/accounts/$accountId")({ component: AccountPage });

function AccountPage() {
  const { t } = useI18n();
  const { accountId } = Route.useParams();
  const q = useAccount(accountId);
  const issues = useIssues(undefined, accountId);
  const sponsor = accountId.startsWith("sponsor:");
  const active = useCampaigns("active", { enabled: sponsor });
  const campaign = active.data?.find((c) => c.sponsor_account === accountId);
  return (
    <>
      <Link to="/accounts" className="inline-flex items-center gap-1 text-sm text-ink-2 hover:text-ink [&_svg]:size-4">
        <ChevronLeft aria-hidden />
        {t("nav.accounts")}
      </Link>
      <PageHeader
        title={<span className="mono">{accountId}</span>}
        actions={
          <RequirePermission perm="bp.adjust">
            <NewIssueDialog account={accountId} />
          </RequirePermission>
        }
      />
      <QueryState query={q} skeleton={<Skeleton className="h-48 w-full rounded-card" />}>
        {(a) => {
          const gap = sliceGap(a);
          return (
            <Card className="grid gap-4">
              <div className="grid gap-1">
                <span className="text-sm text-muted">{t("accounts.balance")}</span>
                <Points value={a.balance} className="text-3xl font-bold" />
              </div>
              {gap !== 0 && (
                <p role="alert" className="m-0 rounded-control border border-red/30 bg-red-bg p-3 text-sm font-semibold text-red">
                  {t("accounts.sliceMismatch", { n: formatPoints(gap) })}
                </p>
              )}
              <SliceBar slices={a.slices} balance={a.balance} />
              <table className="w-full max-w-md border-collapse text-sm" aria-label={t("accounts.slices")}>
                <thead>
                  <tr>
                    <th className="text-left text-xs text-muted">{t("accounts.slice")}</th>
                    <th className="text-right text-xs text-muted">{t("accounts.balance")}</th>
                  </tr>
                </thead>
                <tbody>
                  {a.slices.map((b, i) => (
                    // biome-ignore lint/suspicious/noArrayIndexKey: a slice is its position
                    <tr key={i} className="border-t border-line">
                      <td className="num py-1">{i}</td>
                      <td className="py-1 text-right">
                        <Points value={b} />
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </Card>
          );
        }}
      </QueryState>
      {campaign && (
        <p className="m-0 text-sm">
          {t("accounts.activeCampaign")}{" "}
          <Link to="/campaigns/$campaignId" params={{ campaignId: campaign.id }} className="mono underline underline-offset-4">
            {campaign.activity}
          </Link>
        </p>
      )}
      <h2 className="m-0 text-lg font-semibold">{t("nav.issues")}</h2>
      <QueryState query={issues} skeleton={<Skeleton className="h-48 w-full rounded-card" />}>
        {(rows) => <IssueTable rows={rows} />}
      </QueryState>
    </>
  );
}
