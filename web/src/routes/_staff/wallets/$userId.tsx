import { createFileRoute, Link } from "@tanstack/react-router";
import { ChevronLeft } from "lucide-react";
import { useEffect, useState } from "react";
import { CopyButton } from "../../../components/CopyButton";
import { PageHeader } from "../../../components/PageHeader";
import { QueryState } from "../../../components/QueryState";
import { RequirePermission } from "../../../components/RequirePermission";
import { Button } from "../../../components/ui/button";
import { Card } from "../../../components/ui/card";
import { Skeleton } from "../../../components/ui/skeleton";
import { NewAdjustmentDialog } from "../../../features/adjustments/components/NewAdjustmentDialog";
import { useWallet } from "../../../features/wallets/api";
import { EntriesTable } from "../../../features/wallets/components/EntriesTable";
import { WalletSummary } from "../../../features/wallets/components/WalletSummary";
import { ENTRY_TYPES, filterEntries, pushRecent, RECENT_KEY } from "../../../features/wallets/filter";
import { formatVientiane } from "../../../lib/dates";
import { useI18n } from "../../../lib/i18n";

export const Route = createFileRoute("/_staff/wallets/$userId")({ component: Wallet });

// Keyed by user: moving from one wallet to another (palette, links) starts a fresh page, so no
// filter or half-filled adjustment carries over to the wrong member.
function Wallet() {
  const { userId } = Route.useParams();
  return <WalletView key={userId} userId={userId} />;
}

function WalletView({ userId }: { userId: string }) {
  const { t } = useI18n();
  const q = useWallet(userId);
  const [types, setTypes] = useState<string[]>([]);
  const loaded = q.isSuccess;

  // Remember the wallets staff actually opened (lookup page shows the last five).
  useEffect(() => {
    if (!loaded) return;
    let recent: string[] = [];
    try {
      recent = JSON.parse(localStorage.getItem(RECENT_KEY) ?? "[]");
    } catch {}
    localStorage.setItem(RECENT_KEY, JSON.stringify(pushRecent(Array.isArray(recent) ? recent : [], userId)));
  }, [loaded, userId]);

  return (
    <>
      <Link to="/wallets" className="inline-flex items-center gap-1 text-sm text-ink-2 hover:text-ink [&_svg]:size-4">
        <ChevronLeft aria-hidden />
        {t("nav.wallets")}
      </Link>
      <PageHeader
        title={
          <span className="flex min-w-0 items-center gap-2">
            <span className="mono text-2xl font-bold [overflow-wrap:anywhere]">{userId}</span>
            <CopyButton value={userId} label={t("wallet.userId")} />
          </span>
        }
        subtitle={
          q.data?.pages[0]
            ? `${t("wallet.lastActivity")}: ${q.data.pages[0].last_activity_at ? formatVientiane(q.data.pages[0].last_activity_at) : "—"}`
            : undefined
        }
        actions={
          <RequirePermission perm="bp.adjust">
            <NewAdjustmentDialog userId={userId} />
          </RequirePermission>
        }
      />
      <QueryState
        query={q}
        skeleton={
          <div className="grid gap-4">
            <div className="grid gap-4 sm:grid-cols-3">
              <Skeleton className="h-32 rounded-card" />
              <Skeleton className="h-32 rounded-card" />
              <Skeleton className="h-32 rounded-card" />
            </div>
            <Skeleton className="h-72 rounded-card" />
          </div>
        }
      >
        {(data) => {
          const first = data.pages[0];
          const entries = data.pages.flatMap((p) => p?.entries ?? []);
          const shown = filterEntries(entries, types);
          return (
            <div className="grid gap-6">
              <WalletSummary balance={first?.balance ?? 0} locked={first?.locked ?? 0} spendable={first?.spendable ?? 0} />
              <section className="grid gap-3">
                <div className="flex flex-wrap items-center justify-between gap-3">
                  <h2 className="m-0 text-lg font-semibold">{t("wallet.entries")}</h2>
                  {entries.length > 0 && (
                    <fieldset className="m-0 flex flex-wrap gap-1.5 border-0 p-0">
                      <legend className="sr-only">{t("wallet.type")}</legend>
                      {ENTRY_TYPES.map((ty) => (
                        <button
                          key={ty}
                          type="button"
                          aria-pressed={types.includes(ty)}
                          onClick={() => setTypes((s) => (s.includes(ty) ? s.filter((x) => x !== ty) : [...s, ty]))}
                          className="h-8 rounded-pill border border-line-strong bg-surface px-3 text-sm text-ink-2 hover:bg-hover aria-pressed:border-ink aria-pressed:bg-ink aria-pressed:font-semibold aria-pressed:text-surface"
                        >
                          {ty}
                        </button>
                      ))}
                    </fieldset>
                  )}
                </div>
                {entries.length === 0 ? (
                  <Card className="grid justify-items-center gap-1 py-10 text-center">
                    <b className="text-base">{t("wallet.emptyTitle")}</b>
                    <span className="max-w-sm text-sm text-muted">{t("wallet.emptyHelp")}</span>
                  </Card>
                ) : (
                  <EntriesTable rows={shown} />
                )}
                {q.hasNextPage && (
                  <Button className="justify-self-center" disabled={q.isFetchingNextPage} onClick={() => q.fetchNextPage()}>
                    {t("wallet.more")}
                  </Button>
                )}
              </section>
            </div>
          );
        }}
      </QueryState>
    </>
  );
}
