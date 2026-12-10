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
import { useMe } from "../../../features/auth/me";
import { type Bucket, inBucket } from "../../../features/wallets/activity";
import { useWallet } from "../../../features/wallets/api";
import { ACTIVITY_HEADING, Activity } from "../../../features/wallets/components/Activity";
import { BalanceCard } from "../../../features/wallets/components/BalanceCard";
import { MemberRail, PendingCard } from "../../../features/wallets/components/MemberRail";
import { useWalletI18n as useI18n } from "../../../features/wallets/i18n";
import { rememberWallet } from "../../../features/wallets/recent";
import { balancesAfter, needsMorePages, sources, unlockSchedule, waterfall, windowOf } from "../../../features/wallets/statement";
import { formatVientiane } from "../../../lib/dates";
import { formatPoints } from "../../../lib/money";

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
  const me = useMe();
  const settings = me.data?.settings;
  // Remember the wallets staff actually opened (lookup page and sidebar show them). An id with
  // no entries is usually a typo: it would only crowd out real wallets.
  const hasEntries = (q.data?.pages[0]?.entries.length ?? 0) > 0;
  useEffect(() => {
    if (hasEntries) rememberWallet(userId);
  }, [hasEntries, userId]);

  const first = q.data?.pages[0];
  const loaded = q.data?.pages.flatMap((p) => p.entries) ?? [];
  // The server's pages until the last 30 days are covered (capped), so the chart covers what it says.
  // A failed page stops that: the chart then says what it covers, and Retry tries once more.
  const { fetchNextPage, isFetchingNextPage, isFetchNextPageError: olderFailed } = q;
  const loadingRange = !olderFailed && needsMorePages(loaded, new Date(), q.hasNextPage);
  useEffect(() => {
    if (loadingRange && !isFetchingNextPage) fetchNextPage();
  }, [loadingRange, isFetchingNextPage, fetchNextPage]);
  // Retry keeps its alert mounted while it runs (so a keyboard user's focus stays on Retry if it
  // fails again) and moves focus to Activity when the older entries arrive.
  const [retrying, setRetrying] = useState(false);
  const retryOlder = async () => {
    if (retrying) return;
    setRetrying(true);
    const r = await fetchNextPage();
    setRetrying(false);
    if (!r.isError) document.getElementById(ACTIVITY_HEADING)?.focus();
  };
  // Buttons stay focusable while a page loads (a disabled button drops keyboard focus to <body>).
  const older = () => {
    if (!isFetchingNextPage) fetchNextPage();
  };

  // Shared by the waterfall's bars and Activity's filter buttons.
  const [filter, setFilter] = useState<Bucket | "all">("all");
  const onBar = (b: Bucket) => setFilter((f) => (f === b ? "all" : b));
  const jump = () => {
    const el = document.getElementById(ACTIVITY_HEADING);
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

      {/* Announced once the wallet arrives; the rest of the page is read on demand. */}
      <p role="status" className="sr-only">
        {first ? t("wallet.loadedSr", { b: formatPoints(first.balance) }) : ""}
      </p>
      <QueryState query={q} skeleton={<WalletSkeleton />}>
        {(data) => {
          // The page quotes the server's policy (LAK rate, lock days, threshold): it shows once /me
          // has answered, or says why not.
          if (!settings)
            return (
              <QueryState query={me} skeleton={<WalletSkeleton />}>
                {() => null}
              </QueryState>
            );
          const page = data.pages[0];
          const entries = data.pages.flatMap((p) => p.entries);
          const balance = page?.balance ?? 0;
          const locked = page?.locked ?? 0;
          const now = new Date();
          const win = windowOf(entries, now, q.hasNextPage);
          const inWindow = entries.filter((x) => Date.parse(x.created_at) >= Date.parse(win.from));
          const steps = waterfall(entries, balance, win);
          const { after, dayEnd } = balancesAfter(entries, balance);
          const filtered = inBucket(entries, filter).length;
          return (
            <>
              <BalanceCard
                settings={settings}
                balance={balance}
                spendable={page?.spendable ?? 0}
                locked={locked}
                unlocks={unlockSchedule(entries, now, locked)}
                steps={steps}
                from={win.from}
                capped={win.capped}
                loadingRange={loadingRange}
                olderFailed={olderFailed}
                count={steps.count}
                filter={filter}
                filtered={filtered}
                onBar={onBar}
                onClear={() => setFilter("all")}
                onJump={jump}
              />
              {/* DOM order: waiting requests, Activity, the rest of the rail. One column reads in
                  that order; wide screens put the requests above the rail beside Activity. */}
              <div className="grid items-start gap-6 lg:grid-cols-[minmax(0,1fr)_320px] lg:grid-rows-[auto_1fr]">
                <div className="lg:col-start-2 lg:row-start-1">
                  <PendingCard userId={userId} />
                </div>
                <div className="min-w-0 lg:col-start-1 lg:row-span-2 lg:row-start-1">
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
                      notice={
                        olderFailed || retrying ? (
                          <div
                            role="alert"
                            className="flex flex-wrap items-center justify-between gap-2 border-b border-line bg-red-bg px-5 py-2.5 text-sm text-red max-[600px]:px-4"
                          >
                            {t("wallet.olderFailed")}
                            <Button size="sm" aria-disabled={retrying} onClick={retryOlder}>
                              {t("query.retry")}
                            </Button>
                          </div>
                        ) : (
                          q.hasNextPage &&
                          !loadingRange && (
                            <div className="flex flex-wrap items-center justify-between gap-2 border-b border-line bg-orange-bg px-5 py-2 text-xs text-orange max-[600px]:px-4">
                              {t("wallet.capTop", { d: formatVientiane(entries.at(-1)?.created_at ?? "") })}
                              <Button size="sm" aria-disabled={isFetchingNextPage} onClick={older}>
                                {t("wallet.more")}
                              </Button>
                            </div>
                          )
                        )
                      }
                      footer={
                        q.hasNextPage &&
                        !olderFailed && (
                          <div className="flex justify-center p-3.5">
                            <Button aria-disabled={isFetchingNextPage} onClick={older}>
                              {t("wallet.more")}
                            </Button>
                          </div>
                        )
                      }
                    />
                  )}
                </div>
                <div className="lg:col-start-2 lg:row-start-2 lg:self-stretch">
                  <MemberRail userId={userId} settings={settings} src={sources(inWindow)} refunds={steps.refunds} />
                </div>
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
