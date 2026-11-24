import { ArrowDownLeft, ArrowUpDown, ArrowUpRight, Hourglass, type LucideIcon, RotateCcw, Undo2 } from "lucide-react";
import { type ReactNode, useState } from "react";
import { Points } from "../../../components/MoneyCell";
import { Card } from "../../../components/ui/card";
import { formatDay, formatTimeVientiane } from "../../../lib/dates";
import { type Translate, useI18n } from "../../../lib/i18n";
import { formatPoints } from "../../../lib/money";
import { BUCKET_TYPES, type Bucket, groupByDay } from "../activity";
import type { Entry } from "../api";
import { filterEntries } from "../filter";

const ICONS: Record<string, LucideIcon> = {
  earn: ArrowUpRight,
  spend: ArrowDownLeft,
  refund: Undo2,
  admin: ArrowUpDown,
  expiry: Hourglass,
  take_back: RotateCcw,
};
const FILTERS: (Bucket | "all")[] = ["all", "earned", "spent", "adjusted", "lost"];

// The wallet's ledger, read like a statement: one group per Vientiane day with its net change.
export function Activity({ entries, footer }: { entries: Entry[]; footer?: ReactNode }) {
  const { t, lang } = useI18n();
  const [show, setShow] = useState<Bucket | "all">("all");
  const shown = show === "all" ? entries : filterEntries(entries, BUCKET_TYPES[show]);
  const groups = groupByDay(shown, new Date());
  return (
    <Card className="overflow-hidden p-0 md:p-0">
      <div className="flex flex-wrap items-center justify-between gap-3 border-b border-line px-5 py-4 max-[600px]:px-4">
        <h2 className="m-0 text-lg font-semibold">{t("wallet.activity")}</h2>
        <fieldset className="m-0 flex flex-wrap gap-0.5 rounded-control border-0 bg-hover p-0.5">
          <legend className="sr-only">{t("wallet.type")}</legend>
          {FILTERS.map((f) => (
            <button
              key={f}
              type="button"
              aria-pressed={show === f}
              onClick={() => setShow(f)}
              className="inline-flex min-h-7 items-center rounded-nested px-2.5 text-sm text-ink-2 hover:text-ink aria-pressed:bg-surface aria-pressed:font-semibold aria-pressed:text-ink aria-pressed:shadow-card"
            >
              {f === "all" ? t("adj.all") : t(`wallet.bucket.${f}`)}
            </button>
          ))}
        </fieldset>
      </div>
      {groups.length === 0 ? (
        <p className="m-0 px-5 py-8 text-center text-sm text-muted">{t("wallet.noMatch")}</p>
      ) : (
        groups.map((g) => (
          <section key={g.day} aria-label={dayLabel(t, g.kind, g.day, lang)}>
            <div className="flex justify-between border-b border-line bg-raised px-5 py-2.5 text-xs font-semibold text-muted max-[600px]:px-4">
              <span>{dayLabel(t, g.kind, g.day, lang)}</span>
              <span className="num">{`${g.net > 0 ? "+" : ""}${formatPoints(g.net)}`}</span>
            </div>
            <ul className="m-0 list-none p-0">
              {g.entries.map((entry) => (
                <Row key={entry.id} entry={entry} />
              ))}
            </ul>
          </section>
        ))
      )}
      {footer}
    </Card>
  );
}

function dayLabel(t: Translate, kind: string, day: string, lang: "lo" | "en"): string {
  if (kind === "today") return t("wallet.today");
  if (kind === "yesterday") return `${t("wallet.yesterday")} · ${formatDay(day, lang)}`;
  return formatDay(day, lang);
}

function Row({ entry }: { entry: Entry }) {
  const Icon = ICONS[entry.type ?? ""] ?? ArrowUpDown;
  const title = entry.reason || entry.rule_key || entry.type;
  return (
    <li className="grid grid-cols-[auto_minmax(0,1fr)_auto] items-center gap-3 border-b border-line px-5 py-3 hover:bg-raised max-[600px]:px-4">
      <span className="grid size-7 place-items-center rounded-control border border-line bg-raised text-ink-2 [&_svg]:size-3.5">
        <Icon aria-hidden />
      </span>
      <span className="grid min-w-0">
        <b className="truncate font-semibold">{title}</b>
        <small className="flex min-w-0 items-center gap-1.5 text-xs text-muted">
          <span className="shrink-0 rounded-pill bg-hover px-1.5 font-semibold whitespace-nowrap text-ink-2">
            {entry.category ? `${entry.type} · ${entry.category}` : entry.type}
          </span>
          <span className="mono min-w-0 truncate text-xs">{`${entry.source_type} ${entry.source_id}`}</span>
        </small>
      </span>
      <span className="grid justify-items-end">
        <Points value={entry.amount ?? 0} signed className="text-base" />
        <small className="num text-xs text-muted">{formatTimeVientiane(entry.created_at ?? "")}</small>
      </span>
    </li>
  );
}
