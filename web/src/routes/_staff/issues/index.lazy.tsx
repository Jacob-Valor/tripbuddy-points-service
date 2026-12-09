import { createLazyFileRoute, useNavigate } from "@tanstack/react-router";
import { X } from "lucide-react";
import { PageHeader } from "../../../components/PageHeader";
import { QueryState } from "../../../components/QueryState";
import { RequirePermission } from "../../../components/RequirePermission";
import { Skeleton } from "../../../components/ui/skeleton";
import { useFundsI18n as useI18n } from "../../../features/funds/i18n";
import { useIssues, usePendingIssues } from "../../../features/issues/api";
import { IssueTable } from "../../../features/issues/components/IssueTable";
import { NewIssueDialog } from "../../../features/issues/components/NewIssueDialog";
import { ISSUE_LIST_LIMIT } from "../../../features/issues/status";
import { issueStatusValues } from "../../../lib/api/generated/admin";

// Pending is the default tab: the issue log is first a queue for the second person. "all" is the
// explicit choice of every status.
export const Route = createLazyFileRoute("/_staff/issues/")({ component: Issues });

function Issues() {
  const { t } = useI18n();
  const search = Route.useSearch();
  const status = search.status ?? "pending";
  const { account } = search;
  const navigate = useNavigate({ from: "/issues/" });
  const list = useIssues(status === "all" ? undefined : status, account);
  const pending = usePendingIssues();
  return (
    <>
      <PageHeader
        title={t("nav.issues")}
        subtitle={t("issues.help")}
        actions={
          <RequirePermission perm="bp.adjust">
            <NewIssueDialog account={account} />
          </RequirePermission>
        }
      />
      <div className="flex flex-wrap items-center gap-3">
        <nav aria-label={t("ks.state")} className="flex flex-wrap gap-1 rounded-control bg-hover p-0.5">
          {[...issueStatusValues, "all" as const].map((s) => (
            <button
              key={s}
              type="button"
              aria-pressed={status === s}
              onClick={() => navigate({ search: { status: s, account } })}
              className="inline-flex h-8 items-center gap-2 rounded-nested px-3 text-sm text-ink-2 hover:text-ink aria-pressed:bg-surface aria-pressed:font-semibold aria-pressed:text-ink aria-pressed:shadow-card"
            >
              {s === "all" ? t("adj.all") : t(`adj.status.${s}`)}
              {s === "pending" && !account && (pending.data?.length ?? 0) > 0 && (
                <span className="num rounded-pill bg-orange-bg px-1.5 text-xs text-orange">{pending.data?.length}</span>
              )}
            </button>
          ))}
        </nav>
        {account && (
          <span className="inline-flex h-8 items-center gap-1 rounded-pill border border-line-strong bg-surface pr-1 pl-3 text-sm">
            {t("issues.account")} <span className="mono">{account}</span>
            <button
              type="button"
              aria-label={t("issues.clearAccount")}
              onClick={() => navigate({ search: { status } })}
              className="grid size-6 place-items-center rounded-pill text-muted hover:bg-hover hover:text-ink [&_svg]:size-3.5"
            >
              <X aria-hidden />
            </button>
          </span>
        )}
      </div>
      <QueryState query={list} skeleton={<Skeleton className="h-96 w-full rounded-card" />}>
        {(rows) => (
          <div className="grid gap-2">
            <IssueTable rows={rows} />
            {rows.length >= ISSUE_LIST_LIMIT && (
              <p className="m-0 text-sm text-muted">{t("issues.capped", { n: ISSUE_LIST_LIMIT })}</p>
            )}
          </div>
        )}
      </QueryState>
    </>
  );
}
