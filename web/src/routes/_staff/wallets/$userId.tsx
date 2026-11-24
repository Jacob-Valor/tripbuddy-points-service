import { createFileRoute, Link } from "@tanstack/react-router";
import { ChevronLeft, Clock, Wallet as WalletIcon } from "lucide-react";
import { useEffect, useState } from "react";
import { CopyButton } from "../../../components/CopyButton";
import { QueryState } from "../../../components/QueryState";
import { RequirePermission } from "../../../components/RequirePermission";
import { Button, buttonClass } from "../../../components/ui/button";
import { Card } from "../../../components/ui/card";
import { Skeleton } from "../../../components/ui/skeleton";
import { NewAdjustmentDialog } from "../../../features/adjustments/components/NewAdjustmentDialog";
import { BUCKET_TYPES, type Bucket } from "../../../features/wallets/activity";
import { useWallet } from "../../../features/wallets/api";
import { ACTIVITY_ID, Activity } from "../../../features/wallets/components/Activity";
import { BalanceCard } from "../../../features/wallets/components/BalanceCard";
import { MemberRail } from "../../../features/wallets/components/MemberRail";
import { filterEntries } from "../../../features/wallets/filter";
import { RECENT_EVENT, rememberWallet } from "../../../features/wallets/recent";
import { balancesAfter, needsMorePages, sources, unlockSchedule, waterfall, windowOf } from "../../../features/wallets/statement";
import { formatVientiane } from "../../../lib/dates";
import { useI18n } from "../../../lib/i18n";

export const Route = createFileRoute("/_staff/wallets/$userId")({ component: Wallet });

// Keyed by user: moving from one wallet to another (palette, links) starts a fresh page, so no
// filter or half-filled adjustment carries over to the wrong member.
function Wallet() {
  const { userId } = Route.useParams();
  return <WalletView key={userId} userId={userId} />;
}

// Spec §9 and the wallet v2 draft: who, one balance explained, activity by day, and what needs
// attention for this member.
function WalletView({ userId }: { userId: string }) {
  const { t } = useI18n();
  const q = useWallet(userId);
  // Remember the wallets staff actually opened (lookup page and sidebar show them). An id with
  // no entries is usually a typo: it would only crowd out real wallets.
  const hasEntries = (q.data?.pages[0]?.entries?.length ?? 0) > 0;
  useEffect(() => {
    if (hasEntries) rememberWallet(localStorage, userId, () => dispatchEvent(new Event(RECENT_EVENT)));
  }, [hasEntries, userId]);

  const first = q.data?.pages[0];
  const loaded = q.data?.pages.flatMap((p) => p?.entries ?? []) ?? [];
  // Pages of 50 until the last 30 days are covered (capped), so the chart covers what it says.
  const loadingRange = needsMorePages(loaded, new Date(), q.hasNextPage);
  const { fetchNextPage, isFetchingNextPage } = q;
  useEffect(() => {
    if (loadingRange && !isFetchingNextPage) fetchNextPage();
  }, [loadingRange, isFetchingNextPage, fetchNextPage]);

  // Shared by the waterfall's bars and Activity's filter buttons.
  const [filter, setFilter] = useState<Bucket | "all">("all");
  const onBar = (b: Bucket) => setFilter((f) => (f === b ? "all" : b));
  const jump = () => {
    const el = document.getElementById(ACTIVITY_ID);
    el?.scrollIntoView({ behavior: matchMedia("(prefers-reduced-motion: reduce)").matches ? "auto" : "smooth" });
    el?.focus({ preventScroll: true });
  };
  return (
    <>
      <Link to="/wallets" className="inline-flex items-center gap-1 text-sm text-ink-2 hover:text-ink [&_svg]:size-4">
        <ChevronLeft aria-hidden />
        {t("nav.wallets")}
      </Link>

      <header className="flex flex-wrap items-center gap-4 max-[600px]:grid max-[600px]:grid-cols-[auto_minmax(0,1fr)]">
        <span className="grid size-13 shrink-0 place-items-center rounded-card border border-line bg-raised text-ink-2 [&_svg]:size-6">
          <WalletIcon aria-hidden />
        </span>
        <div className="grid min-w-0 flex-1 gap-0.5">
          {/* The copy button sits beside the heading, so the heading's name is just the id. */}
          <div className="flex min-w-0 items-center gap-2">
            <h1 className="m-0 min-w-0 font-mono text-2xl font-bold tracking-tight [overflow-wrap:anywhere] max-[600px]:text-lg">
              {userId}
            </h1>
            <CopyButton value={userId} label={t("wallet.userId")} />
          </div>
          <span className="flex items-center gap-1.5 text-sm text-muted [&_svg]:size-4">
            <Clock aria-hidden />
            {first ? (
              `${t("wallet.lastActivity")}: ${first.last_activity_at ? `${formatVientiane(first.last_activity_at)} (${t("time.laos")})` : "—"}`
            ) : (
              <Skeleton className="h-3.5 w-44" />
            )}
          </span>
        </div>
        <div className="flex flex-wrap gap-2 max-[600px]:col-span-full max-[600px]:grid max-[600px]:grid-cols-2">
          <Link to="/adjustments" search={{ user: userId }} className={buttonClass({ variant: "secondary" })}>
            {t("wallet.openInAdjustments")}
          </Link>
          <RequirePermission perm="bp.adjust">
            <NewAdjustmentDialog userId={userId} />
          </RequirePermission>
        </div>
      </header>

      <QueryState query={q} skeleton={<WalletSkeleton />}>
        {(data) => {
          const page = data.pages[0];
          const entries = data.pages.flatMap((p) => p?.entries ?? []);
          const balance = page?.balance ?? 0;
          const locked = page?.locked ?? 0;
          const now = new Date();
          const win = windowOf(entries, now, q.hasNextPage);
          const inWindow = entries.filter((x) => Date.parse(x.created_at ?? "") >= Date.parse(win.from));
          const steps = waterfall(entries, balance, win);
          const { after, dayEnd } = balancesAfter(entries, balance);
          const filtered = filter === "all" ? entries.length : filterEntries(entries, BUCKET_TYPES[filter]).length;
          return (
            <>
              <BalanceCard
                balance={balance}
                spendable={page?.spendable ?? 0}
                locked={locked}
                unlocks={unlockSchedule(entries, now, locked)}
                steps={steps}
                from={win.from}
                capped={win.capped}
                loadingRange={loadingRange}
                count={steps.count}
                filter={filter}
                filtered={filtered}
                onBar={onBar}
                onClear={() => setFilter("all")}
                onJump={jump}
              />
              <div className="grid items-start gap-6 lg:grid-cols-[minmax(0,1fr)_320px]">
                {entries.length === 0 ? (
                  <Card className="grid justify-items-center gap-1.5 py-12 text-center">
                    <img src="/buddy-happy.png" alt="" width={56} height={60} />
                    <b className="text-lg">{t("wallet.emptyTitle")}</b>
                    <span className="max-w-sm text-sm text-muted">{t("wallet.emptyHelp")}</span>
                  </Card>
                ) : (
                  <Activity
                    entries={entries}
                    dayEnd={dayEnd}
                    after={after}
                    filter={filter}
                    onFilter={setFilter}
                    capNote={
                      q.hasNextPage ? t("wallet.capTop", { d: formatVientiane(entries.at(-1)?.created_at ?? "") }) : undefined
                    }
                    footer={
                      q.hasNextPage && (
                        <div className="flex justify-center p-3.5">
                          <Button disabled={isFetchingNextPage} onClick={() => fetchNextPage()}>
                            {t("wallet.more")}
                          </Button>
                        </div>
                      )
                    }
                  />
                )}
                <MemberRail userId={userId} src={sources(inWindow)} refunds={steps.refunds} />
              </div>
            </>
          );
        }}
      </QueryState>
    </>
  );
}

function WalletSkeleton() {
  return (
    <>
      <Skeleton className="h-64 w-full rounded-card" />
      <div className="grid items-start gap-6 lg:grid-cols-[minmax(0,1fr)_320px]">
        <Skeleton className="h-96 rounded-card" />
        <Skeleton className="h-48 rounded-card" />
      </div>
    </>
  );
}
