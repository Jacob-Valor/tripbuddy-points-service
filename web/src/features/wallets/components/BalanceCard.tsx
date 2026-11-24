import { useState } from "react";
import { Points } from "../../../components/MoneyCell";
import { cn } from "../../../lib/cn";
import { formatDay } from "../../../lib/dates";
import { useI18n } from "../../../lib/i18n";
import { formatLAK, formatPoints, pointsToLAK, signedPoints as signed } from "../../../lib/money";
import type { Bucket } from "../activity";
import type { Waterfall as Steps, Unlocks } from "../statement";
import { Waterfall } from "./Waterfall";

const dayOf = (iso: string) => new Date(Date.parse(iso) + 7 * 3600_000).toISOString().slice(0, 10);
const timeOf = (iso: string) => new Date(Date.parse(iso) + 7 * 3600_000).toISOString().slice(11, 16);

// One balance, explained (spec §9): what can be used now, what is still locked and when it unlocks,
// and how the balance got here over the last 30 days (D: a waterfall whose bars filter Activity).
export function BalanceCard({
  balance,
  spendable,
  locked,
  unlocks,
  steps,
  from,
  capped,
  loadingRange,
  olderFailed,
  count,
  filter,
  filtered,
  onBar,
  onClear,
  onJump,
}: {
  balance: number;
  spendable: number;
  locked: number;
  unlocks: Unlocks;
  steps: Steps;
  from: string;
  capped: boolean;
  loadingRange: boolean;
  olderFailed: boolean;
  count: number;
  filter: Bucket | "all";
  filtered: number;
  onBar: (b: Bucket) => void;
  onClear: () => void;
  onJump: () => void;
}) {
  const { t, lang } = useI18n();
  const spendPct = balance > 0 ? Math.round((spendable / balance) * 100) : 0;
  // The window's edge to the minute when the cap cut a day in two.
  const day = formatDay(dayOf(from), lang);
  const fromLabel = capped ? `${day} ${timeOf(from)}` : day;
  const nums = { d: fromLabel, n: count, s: formatPoints(steps.start), b: formatPoints(balance), net: signed(steps.net) };
  const note = loadingRange
    ? t("wallet.noteLoading")
    : (olderFailed
        ? t("wallet.noteFailed", nums)
        : capped
          ? t("wallet.noteCapped", { ...nums, cap: count })
          : t("wallet.noteFull", nums)) + (steps.refunds ? t("wallet.spentNet", { r: signed(steps.refunds) }) : "");
  return (
    <section className="grid overflow-hidden rounded-card border border-line bg-surface shadow-card min-[901px]:grid-cols-[minmax(0,1.1fr)_minmax(0,1fr)]">
      <div className="grid content-start gap-1 p-5 md:p-6">
        <h2 className="m-0 text-xs font-semibold text-muted">{t("wallet.balance")}</h2>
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
        {locked > 0 && <UnlockList unlocks={unlocks} locked={locked} />}
      </div>

      <div className="flex flex-col gap-1 border-line p-5 max-[900px]:border-t md:p-6 min-[901px]:border-l">
        <h2 className="m-0 text-xs font-semibold text-muted">
          {capped ? t("wallet.since", { d: fromLabel }) : t("wallet.last30")}
        </h2>
        {steps.count === 0 && !loadingRange ? (
          <p className="m-0 text-sm text-muted">{t("wallet.noMovement")}</p>
        ) : (
          <>
            <Waterfall
              steps={steps}
              balance={balance}
              startLabel={{ wide: fromLabel, narrow: day }}
              filter={filter}
              onBar={onBar}
            />
            {/* What the bars did to Activity, said right under them; on one column a jump down. */}
            <div className="mt-1 flex flex-wrap items-center gap-x-2 text-xs text-muted">
              {filter === "all" ? (
                t("wallet.hintIdle")
              ) : (
                <>
                  <span>
                    {t("wallet.hintOn", { f: "" })}
                    <b className="text-ink">{t(`wallet.bucket.${filter}`)}</b>
                  </span>
                  ·
                  <button type="button" onClick={onClear} className={linkButton}>
                    {t("wallet.showAll")}
                  </button>
                  <button type="button" onClick={onJump} className={cn(linkButton, "lg:hidden")}>
                    {t("wallet.jump", { n: filtered })}
                  </button>
                </>
              )}
            </div>
            <p className={cn("m-0 mt-1.5 text-xs", capped ? "text-orange" : "text-muted")}>{note}</p>
          </>
        )}
      </div>
    </section>
  );
}

const linkButton =
  "inline-flex min-h-6 items-center px-0.5 font-semibold text-ink underline underline-offset-4 pointer-coarse:min-h-11";

// Earnings still locked, by the day they unlock, checked against the server's locked total. Folded
// by default on phones so the chart comes sooner; the summary still shows when the list is short.
function UnlockList({ unlocks, locked }: { unlocks: Unlocks; locked: number }) {
  const { t, lang } = useI18n();
  const [open, setOpen] = useState(() => !matchMedia("(max-width: 760px)").matches);
  const today = dayOf(new Date().toISOString());
  const tomorrow = dayOf(new Date(Date.now() + 86_400_000).toISOString());
  return (
    <details open={open} onToggle={(e) => setOpen(e.currentTarget.open)} className="group mt-4 border-t border-line pt-3">
      <summary className="flex min-h-6 cursor-pointer list-none items-center gap-2 text-xs font-semibold text-muted [&::-webkit-details-marker]:hidden">
        <h3 className="m-0 text-xs font-semibold">{t("wallet.unlockSoon")}</h3>
        <b className={cn("num ml-auto text-sm", unlocks.short ? "text-orange" : "text-ink")}>
          {unlocks.short
            ? t("wallet.ofLocked", { x: formatPoints(unlocks.listed), y: formatPoints(locked) })
            : formatPoints(locked)}
          {unlocks.short && <span className="sr-only"> {t("wallet.ofLockedSr")}</span>}
        </b>
        <span aria-hidden className="size-1.5 rotate-45 border-r-[1.5px] border-b-[1.5px] border-muted group-open:-rotate-135" />
      </summary>
      <ul className="m-0 mt-2 grid list-none gap-1.5 p-0 text-sm">
        {unlocks.days.map((d) => (
          <li key={d.day} className="flex justify-between gap-2">
            <span className="text-ink-2">
              {d.day === today
                ? t("wallet.today")
                : d.day === tomorrow
                  ? `${t("wallet.tomorrow")} · ${formatDay(d.day, lang)}`
                  : formatDay(d.day, lang)}
            </span>
            <b className="num font-semibold">+{formatPoints(d.points)}</b>
          </li>
        ))}
      </ul>
      <p className={cn("m-0 mt-2 text-xs", unlocks.short ? "text-orange" : "text-muted")}>
        {unlocks.short
          ? t("wallet.unlockShort", { x: formatPoints(unlocks.listed), y: formatPoints(locked) })
          : t("wallet.unlockRule")}
      </p>
    </details>
  );
}

function Part({ label, help, value, swatch }: { label: string; help: string; value: number; swatch: string }) {
  return (
    <div className="grid content-start gap-px">
      <span className="flex items-center gap-2 text-sm font-semibold text-ink-2">
        <span aria-hidden className={cn("size-2.5 rounded-pill", swatch)} />
        {label}
      </span>
      <Points value={value} className="text-lg font-bold" />
      <small className="text-xs text-muted">{help}</small>
    </div>
  );
}
