import { type KeyboardEvent, useEffect, useRef, useState } from "react";
import { useI18n } from "../../../lib/i18n";
import { formatPoints } from "../../../lib/money";
import { BUCKET_TYPES, type Bucket } from "../activity";
import type { Waterfall as Steps } from "../statement";

const BUCKETS = Object.keys(BUCKET_TYPES) as Bucket[];
const signed = (n: number) => `${n > 0 ? "+" : n < 0 ? "−" : ""}${formatPoints(Math.abs(n))}`;
// A round top for the axis: 12,400 → 15,000; 48,200 → 60,000.
const niceMax = (v: number) => {
  const p = 10 ** Math.floor(Math.log10(Math.max(v, 1)));
  return [1, 1.5, 2, 2.5, 3, 4, 5, 6, 8, 10].map((k) => k * p).find((x) => x >= v * 1.08) ?? 10 * p;
};

// Start balance → earned, spent, staff adjustments, expired → today's balance. Each bucket bar is a
// toggle button that filters Activity. The start is worked out, so its outline is dashed; the
// balances are light slabs so the movements carry the colour. Drawn to its box's width: narrow
// boxes drop the y axis (every bar prints its value) and, in Lao, stagger the axis labels.
export function Waterfall({
  steps,
  balance,
  startLabel,
  filter,
  onBar,
}: {
  steps: Steps;
  balance: number;
  startLabel: { wide: string; narrow: string };
  filter: Bucket | "all";
  onBar: (b: Bucket) => void;
}) {
  const { t, lang } = useI18n();
  const box = useRef<HTMLDivElement>(null);
  const [size, setSize] = useState({ w: 0, h: 0 });
  useEffect(() => {
    const el = box.current;
    if (!el) return;
    const ro = new ResizeObserver(() => setSize({ w: el.clientWidth, h: el.clientHeight }));
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  const { w: W, h: H } = size;
  const narrow = W < 480;
  const tiny = W < 360;
  const stagger = tiny && lang === "lo";
  const twoLine = steps.refunds > 0 && !stagger; // "(net)" under Spent
  const p = { l: narrow ? 4 : 52, r: 4, t: 24, b: stagger || twoLine ? 40 : 26 };
  let run = steps.start;
  const levels = [steps.start, balance, ...BUCKETS.map((b) => (run += steps.totals[b]))];
  const hi = niceMax(Math.max(...levels));
  const iw = W - p.l - p.r;
  const ih = H - p.t - p.b;
  const y = (v: number) => p.t + ih - (v / hi) * ih;
  const slot = iw / 6;
  const bw = Math.min(64, slot * 0.58);
  const valSize = tiny ? 10.5 : 12;
  const labSize = tiny && lang !== "lo" ? 10.5 : 12;
  const labelY = (k: number) => (stagger ? (k % 2 === 0 ? H - 22 : H - 6) : twoLine ? H - 20 : H - 6);

  const onKey = (b: Bucket) => (e: KeyboardEvent) => {
    if (e.key !== "Enter" && e.key !== " ") return;
    e.preventDefault();
    onBar(b);
  };

  const cols: { key: "start" | Bucket | "end"; label: string; value: number; from: number; to: number }[] = [];
  let level = steps.start;
  cols.push({
    key: "start",
    label: W >= 700 ? startLabel.wide : startLabel.narrow,
    value: steps.start,
    from: 0,
    to: steps.start,
  });
  for (const b of BUCKETS) {
    const v = steps.totals[b];
    cols.push({
      key: b,
      label: slot < 110 ? t(`wallet.short.${b}`) : t(`wallet.bucket.${b}`),
      value: v,
      from: level,
      to: level + v,
    });
    level += v;
  }
  cols.push({ key: "end", label: t("wallet.today"), value: balance, from: 0, to: balance });

  return (
    <div ref={box} className="relative min-h-[230px] flex-1 max-[760px]:min-h-[210px]">
      {W > 0 && H > 0 && (
        // biome-ignore lint/a11y/useSemanticElements: an <svg> cannot be a <fieldset>; the group names the chart around its bar buttons.
        <svg
          role="group"
          aria-label={t("wallet.chartAria", { s: formatPoints(steps.start), d: startLabel.wide, b: formatPoints(balance) })}
          className="absolute inset-0 size-full overflow-visible"
        >
          {[0, hi / 2, hi].map((v) => (
            <g key={v}>
              <line x1={p.l} x2={W - p.r} y1={y(v)} y2={y(v)} className="stroke-line" />
              {!narrow && (
                <text x={p.l - 8} y={y(v) + 4} textAnchor="end" className="num fill-muted" fontSize={12}>
                  {formatPoints(v)}
                </text>
              )}
            </g>
          ))}
          {cols.map((c, k) => {
            const ends = c.key === "start" || c.key === "end";
            const real = Math.abs(y(c.from) - y(c.to));
            // A small movement still gets a 6px bar, centred on where it sits; a zero draws none.
            const h = ends || c.value === 0 ? real : Math.max(6, real);
            const top = Math.min(y(c.from), y(c.to)) - (h - real) / 2;
            const bx = p.l + k * slot + (slot - bw) / 2;
            const on = filter === c.key;
            const fill = ends ? "fill-hover" : c.value > 0 ? "fill-green" : c.value < 0 ? "fill-red" : "fill-line-strong";
            const edge = on ? "stroke-ink [stroke-width:2]" : ends ? "stroke-muted [stroke-width:1]" : "";
            const vy = top - 7 - (stagger && k % 2 ? 13 : 0);
            const bar = (
              <>
                <rect
                  x={bx}
                  y={top}
                  width={bw}
                  height={h}
                  rx={6}
                  className={`${fill} ${edge}`}
                  strokeDasharray={c.key === "start" && !on ? "4 3" : undefined}
                />
                <text x={bx + bw / 2} y={vy} textAnchor="middle" className="num fill-ink font-semibold" fontSize={valSize}>
                  {ends ? formatPoints(c.value) : signed(c.value)}
                </text>
                <text
                  x={bx + bw / 2}
                  y={labelY(k)}
                  textAnchor="middle"
                  className={on ? "fill-ink font-semibold" : "fill-muted"}
                  fontSize={labSize}
                >
                  {c.label}
                  {c.key === "spent" && twoLine && (
                    <tspan x={bx + bw / 2} dy={14}>
                      {t("wallet.netMark")}
                    </tspan>
                  )}
                </text>
              </>
            );
            const connector =
              k < cols.length - 1 ? (
                <line x1={bx + bw} x2={bx + slot} y1={y(c.to)} y2={y(c.to)} className="stroke-muted" strokeDasharray="3 3" />
              ) : null;
            if (ends) {
              return (
                <g key={c.key}>
                  {bar}
                  {connector}
                </g>
              );
            }
            const b = c.key as Bucket;
            const hx = p.l + k * slot + 2;
            const hy = p.t - 22;
            const label = t(`wallet.bucket.${b}`);
            return (
              <g key={c.key}>
                {/* biome-ignore lint/a11y/useSemanticElements: an SVG group cannot be a <button>; role, tabIndex and keys make it one. */}
                <g
                  role="button"
                  tabIndex={0}
                  aria-pressed={on}
                  aria-label={
                    b === "spent" && steps.refunds
                      ? t("wallet.barAriaNet", { l: label, v: signed(c.value), r: signed(steps.refunds) })
                      : t("wallet.barAria", { l: label, v: signed(c.value) })
                  }
                  onClick={() => onBar(b)}
                  onKeyDown={onKey(b)}
                  className="group cursor-pointer outline-none"
                >
                  <rect
                    x={hx}
                    y={hy}
                    width={slot - 4}
                    height={H + 4 - hy}
                    rx={8}
                    className="fill-transparent group-hover:fill-hover group-focus-visible:stroke-accent group-focus-visible:[stroke-width:2]"
                  />
                  <rect
                    x={hx + 3}
                    y={hy + 3}
                    width={slot - 10}
                    height={H - 2 - hy}
                    rx={6}
                    className="fill-none group-focus-visible:stroke-ink group-focus-visible:[stroke-width:2]"
                  />
                  {bar}
                </g>
                {connector}
              </g>
            );
          })}
        </svg>
      )}
    </div>
  );
}
