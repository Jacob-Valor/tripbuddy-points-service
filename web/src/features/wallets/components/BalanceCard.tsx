import { ArrowDownLeft, ArrowUpDown, ArrowUpRight, Hourglass, type LucideIcon } from "lucide-react";
import { Points } from "../../../components/MoneyCell";
import { cn } from "../../../lib/cn";
import { formatVientiane } from "../../../lib/dates";
import { useI18n } from "../../../lib/i18n";
import { formatLAK, formatPoints, pointsToLAK } from "../../../lib/money";
import type { Bucket, Summary } from "../activity";

const BUCKETS: { key: Bucket; icon: LucideIcon }[] = [
  { key: "earned", icon: ArrowUpRight },
  { key: "spent", icon: ArrowDownLeft },
  { key: "adjusted", icon: ArrowUpDown },
  { key: "lost", icon: Hourglass },
];

const signed = (n: number) => `${n > 0 ? "+" : ""}${formatPoints(n)}`;

// One balance, explained (spec §9): what can be used now, what is still locked, and what moved in
// the last 30 days, saying so when the loaded entries do not reach back that far.
export function BalanceCard({
  balance,
  spendable,
  locked,
  summary,
}: {
  balance: number;
  spendable: number;
  locked: number;
  summary: Summary;
}) {
  const { t } = useI18n();
  const spendPct = balance > 0 ? Math.round((spendable / balance) * 100) : 0;
  const biggest = Math.max(1, ...BUCKETS.map((b) => Math.abs(summary.totals[b.key])));
  return (
    <section className="grid overflow-hidden rounded-card border border-line bg-surface shadow-card lg:grid-cols-[minmax(0,1.1fr)_minmax(0,1fr)]">
      <div className="grid content-start gap-1 p-5 md:p-6">
        <span className="text-xs font-semibold text-muted">{t("wallet.balance")}</span>
        <span className="flex flex-wrap items-baseline gap-x-2.5">
          <Points value={balance} className="text-3xl leading-tight font-bold tracking-tight" />
          <span className="font-semibold text-muted">{t("common.points")}</span>
        </span>
        <span className="num text-muted">= {formatLAK(pointsToLAK(balance))}</span>
        <div
          role="img"
          aria-label={t("wallet.split", { spendable: formatPoints(spendable), locked: formatPoints(locked) })}
          className="mt-5 mb-3 flex h-2.5 gap-0.5 overflow-hidden rounded-pill bg-hover"
        >
          {balance > 0 && <span className="h-full bg-ink-2" style={{ width: `${spendPct}%` }} />}
          {locked > 0 && (
            <span className="h-full flex-1 bg-surface bg-[repeating-linear-gradient(-45deg,var(--muted),var(--muted)_2px,transparent_2px,transparent_5px)] shadow-[inset_0_0_0_1px_var(--muted)]" />
          )}
        </div>
        <div className="grid grid-cols-2 gap-3">
          <Part label={t("wallet.spendable")} help={t("wallet.spendableHelp")} value={spendable} swatch="bg-ink-2" />
          <Part
            label={t("wallet.locked")}
            help={t("wallet.lockedHelp")}
            value={locked}
            swatch="border border-muted bg-[repeating-linear-gradient(-45deg,var(--muted),var(--muted)_2px,transparent_2px,transparent_4px)]"
          />
        </div>
      </div>
      <div className="grid content-start gap-3 border-line p-5 max-lg:border-t md:p-6 lg:border-l">
        <h2 className="m-0 text-xs font-semibold text-muted">{t("wallet.last30")}</h2>
        {summary.count === 0 ? (
          <p className="m-0 text-sm text-muted">{t("wallet.noMovement")}</p>
        ) : (
          <>
            <ul className="m-0 grid list-none gap-2.5 p-0">
              {BUCKETS.map(({ key, icon: Icon }) => {
                const n = summary.totals[key];
                return (
                  <li key={key} className="grid grid-cols-[auto_1fr_auto] items-center gap-x-3 gap-y-1">
                    <span className="grid size-7 place-items-center rounded-control border border-line bg-raised text-ink-2 [&_svg]:size-3.5">
                      <Icon aria-hidden />
                    </span>
                    <span>{t(`wallet.bucket.${key}`)}</span>
                    <b className={cn("num", n > 0 ? "text-green" : n < 0 ? "text-red" : "text-muted")}>{signed(n)}</b>
                    {/* A zero bucket keeps the row height but draws no track: an empty track reads as a divider. */}
                    <span
                      aria-hidden
                      className={cn("col-span-full h-1 overflow-hidden rounded-pill bg-hover", n === 0 && "invisible")}
                    >
                      <span
                        className="block h-full rounded-pill bg-line-strong"
                        style={{ width: `${Math.round((Math.abs(n) / biggest) * 100)}%` }}
                      />
                    </span>
                  </li>
                );
              })}
            </ul>
            <p className="m-0 text-xs text-muted">
              {summary.complete
                ? t("wallet.coverAll", { net: signed(summary.net) })
                : t("wallet.coverPart", {
                    n: summary.count,
                    date: formatVientiane(summary.oldest ?? "").slice(0, 10),
                    net: signed(summary.net),
                  })}
            </p>
          </>
        )}
      </div>
    </section>
  );
}

function Part({ label, help, value, swatch }: { label: string; help: string; value: number; swatch: string }) {
  return (
    <div className="grid content-start gap-px">
      <span className="flex items-center gap-2 text-sm font-semibold text-ink-2">
        <span aria-hidden className={cn("size-2.5 rounded-nested", swatch)} />
        {label}
      </span>
      <Points value={value} className="text-lg font-bold" />
      <small className="text-xs text-muted">{help}</small>
    </div>
  );
}
