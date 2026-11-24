import { Link } from "@tanstack/react-router";
import {
  ArrowDownLeft,
  ArrowUpDown,
  ArrowUpRight,
  ChevronDown,
  Hourglass,
  type LucideIcon,
  RotateCcw,
  Undo2,
} from "lucide-react";
import { type ReactNode, useEffect, useRef, useState } from "react";
import { Points } from "../../../components/MoneyCell";
import { Button } from "../../../components/ui/button";
import { Card } from "../../../components/ui/card";
import { formatDay, formatTimeVientiane, formatVientiane } from "../../../lib/dates";
import { type Translate, useI18n } from "../../../lib/i18n";
import { formatPoints, signedPoints } from "../../../lib/money";
import { BUCKET_TYPES, type Bucket, groupByDay } from "../activity";
import type { Entry } from "../api";
import { filterEntries } from "../filter";
import { entryTitle, typeLabel } from "../labels";

const ICONS: Record<string, LucideIcon> = {
  earn: ArrowUpRight,
  spend: ArrowDownLeft,
  refund: Undo2,
  admin: ArrowUpDown,
  expiry: Hourglass,
  take_back: RotateCcw,
};
const FILTERS: (Bucket | "all")[] = ["all", "earned", "spent", "adjusted", "lost"];

// The wallet's ledger, read like a statement: one group per Vientiane day with its net change and
// the balance at the end of that day. The filter is shared with the waterfall's bars. A row opens
// to its id, exact time, source and the balance right after it; open rows survive re-renders
// (refetches, Older entries) because the open set is kept by entry id. Whole days are rendered
// about 20 rows at a time, so the rail and the page below are not 200 Tab stops away.
export const ACTIVITY_HEADING = "wallet-activity";
const STEP = 20;

export function Activity({
  entries,
  dayEnd,
  after,
  filter,
  onFilter,
  notice,
  footer,
}: {
  entries: Entry[];
  dayEnd: Record<string, number>;
  after: Map<number, number>;
  filter: Bucket | "all";
  onFilter: (f: Bucket | "all") => void;
  // Said above the rows: what isn't loaded (the cap) or what failed to load.
  notice?: ReactNode;
  // After the last loaded row: Older entries.
  footer?: ReactNode;
}) {
  const { t, lang } = useI18n();
  const [open, setOpen] = useState<ReadonlySet<number>>(new Set());
  // Any filter change, including back to one seen before, starts again at the first rows.
  const [n, setN] = useState(STEP);
  const [seen, setSeen] = useState(filter);
  if (seen !== filter) {
    setSeen(filter);
    setN(STEP);
  }
  // After Show more, focus moves to the first row it added (index into the rendered rows).
  const list = useRef<HTMLDivElement>(null);
  const focusRow = useRef<number | null>(null);
  useEffect(() => {
    if (focusRow.current === null) return;
    list.current?.querySelectorAll<HTMLButtonElement>("li > button")[focusRow.current]?.focus();
    focusRow.current = null;
  });
  const shown = filter === "all" ? entries : filterEntries(entries, BUCKET_TYPES[filter]);
  const groups = groupByDay(shown, new Date());
  // Whole days only, so a day's net and end-of-day balance always describe every row under it.
  const visible: typeof groups = [];
  let rows = 0;
  for (const g of groups) {
    if (rows >= n) break;
    visible.push(g);
    rows += g.entries.length;
  }
  const hidden = shown.length - rows;
  const toggle = (id: number) =>
    setOpen((s) => {
      const next = new Set(s);
      if (!next.delete(id)) next.add(id);
      return next;
    });
  return (
    <Card role="region" aria-labelledby={ACTIVITY_HEADING} className="overflow-hidden p-0 md:p-0">
      <div className="flex flex-wrap items-center justify-between gap-3 border-b border-line px-5 py-4 max-[600px]:px-4">
        <h2 id={ACTIVITY_HEADING} tabIndex={-1} className="m-0 scroll-mt-24 text-lg font-semibold">
          {t("wallet.activity")}
        </h2>
        <fieldset className="m-0 flex flex-wrap gap-0.5 rounded-control border-0 bg-hover p-0.5">
          <legend className="sr-only">{t("wallet.type")}</legend>
          {FILTERS.map((f) => (
            <button
              key={f}
              type="button"
              aria-pressed={filter === f}
              onClick={() => onFilter(f)}
              className="inline-flex min-h-7 items-center rounded-nested px-2.5 text-sm text-ink-2 hover:text-ink aria-pressed:bg-surface aria-pressed:font-semibold aria-pressed:text-ink aria-pressed:shadow-card pointer-coarse:min-h-10"
            >
              {f === "all" ? t("adj.all") : t(`wallet.bucket.${f}`)}
            </button>
          ))}
        </fieldset>
      </div>
      {/* Says what the list now holds when a bar, a filter button, Show more or Older entries changes it. */}
      <p aria-live="polite" className="sr-only">
        {filter === "all"
          ? t("wallet.liveAll", { r: rows, n: shown.length })
          : t("wallet.liveOne", { f: t(`wallet.bucket.${filter}`), r: rows, n: shown.length })}
      </p>
      {notice}
      <div ref={list}>
        {groups.length === 0 ? (
          <p className="m-0 px-5 py-8 text-center text-sm text-muted">{t("wallet.noMatch")}</p>
        ) : (
          visible.map((g) => (
            <div key={g.day}>
              <div className="flex justify-between gap-3 border-b border-line bg-raised px-5 py-2.5 text-xs font-semibold text-muted max-[600px]:px-4">
                <h3 className="m-0 text-xs font-semibold">{dayLabel(t, g.kind, g.day, lang)}</h3>
                <span className="num flex gap-3">
                  <span className="text-ink-2">{signedPoints(g.net)}</span>
                  {dayEnd[g.day] !== undefined && (
                    <span className="font-normal">{t("wallet.dayBal", { b: formatPoints(dayEnd[g.day] ?? 0) })}</span>
                  )}
                </span>
              </div>
              <ul className="m-0 list-none p-0">
                {g.entries.map((entry) => (
                  <Row
                    key={entry.id}
                    entry={entry}
                    after={after.get(entry.id ?? 0)}
                    open={open.has(entry.id ?? 0)}
                    onToggle={() => toggle(entry.id ?? 0)}
                  />
                ))}
              </ul>
            </div>
          ))
        )}
      </div>
      {hidden > 0 ? (
        <div className="flex justify-center p-3.5">
          <Button
            onClick={() => {
              focusRow.current = rows;
              setN(n + STEP);
            }}
          >
            {t("wallet.showMore", { n: Math.min(hidden, STEP) })}
          </Button>
        </div>
      ) : (
        footer
      )}
    </Card>
  );
}

function dayLabel(t: Translate, kind: string, day: string, lang: "lo" | "en"): string {
  if (kind === "today") return t("wallet.today");
  if (kind === "yesterday") return `${t("wallet.yesterday")} · ${formatDay(day, lang)}`;
  return formatDay(day, lang);
}

function Row({ entry, after, open, onToggle }: { entry: Entry; after?: number; open: boolean; onToggle: () => void }) {
  const { t } = useI18n();
  const Icon = ICONS[entry.type ?? ""] ?? ArrowUpDown;
  const kind = typeLabel(t, entry.type);
  const title = entryTitle(t, entry);
  const panel = `entry-${entry.id}`;
  return (
    <li className="border-b border-line">
      <button
        type="button"
        aria-expanded={open}
        aria-controls={open ? panel : undefined}
        onClick={onToggle}
        className="grid w-full grid-cols-[auto_minmax(0,1fr)_auto_auto] items-center gap-3 px-5 py-3 text-left hover:bg-raised max-[600px]:px-4"
      >
        <span className="grid size-7 place-items-center rounded-control border border-line bg-raised text-ink-2 [&_svg]:size-3.5">
          <Icon aria-hidden />
        </span>
        <span className="grid min-w-0">
          <b className="truncate font-semibold">{title}</b>
          {kind !== title && (
            <small className="flex min-w-0 items-center gap-1.5 text-xs text-muted">
              <span className="shrink-0 rounded-pill bg-hover px-1.5 font-semibold whitespace-nowrap text-ink-2">{kind}</span>
            </small>
          )}
        </span>
        <span className="grid justify-items-end">
          <Points value={entry.amount ?? 0} signed className="text-base" />
          <small className="num text-xs text-muted">{formatTimeVientiane(entry.created_at ?? "")}</small>
        </span>
        <ChevronDown aria-hidden className={`size-4 text-muted ${open ? "rotate-180" : ""}`} />
      </button>
      {open && (
        <dl
          id={panel}
          className="m-0 grid grid-cols-[auto_minmax(0,1fr)] gap-x-4 gap-y-1.5 bg-raised px-5 pt-1 pb-3.5 pl-15 text-sm max-[600px]:px-4"
        >
          <dt className="text-muted">{t("wallet.d.id")}</dt>
          <dd className="mono m-0 text-xs leading-5">#{entry.id}</dd>
          <dt className="text-muted">{t("wallet.d.time")}</dt>
          <dd className="num m-0">{formatVientiane(entry.created_at ?? "")}</dd>
          <dt className="text-muted">{t("wallet.d.source")}</dt>
          <dd className="m-0 min-w-0">
            {entry.source_type === "adjustment" && entry.source_id ? (
              <Link
                to="/adjustments/$adjustmentId"
                params={{ adjustmentId: entry.source_id }}
                className="inline-flex min-h-6 items-center font-semibold underline underline-offset-4"
              >
                {t("wallet.openAdjustment")}
              </Link>
            ) : (
              <span className="mono text-xs leading-5 break-all">{`${entry.source_type ?? ""} ${entry.source_id ?? ""}`}</span>
            )}
          </dd>
          {after !== undefined && (
            <>
              <dt className="text-muted">{t("wallet.d.after")}</dt>
              <dd className="num m-0 font-semibold">{formatPoints(after)}</dd>
            </>
          )}
        </dl>
      )}
    </li>
  );
}
