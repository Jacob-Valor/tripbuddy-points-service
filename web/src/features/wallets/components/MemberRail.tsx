import { Link } from "@tanstack/react-router";
import { Points } from "../../../components/MoneyCell";
import { Card, CardTitle } from "../../../components/ui/card";
import { Pill } from "../../../components/ui/pill";
import { Skeleton } from "../../../components/ui/skeleton";
import { formatVientiane } from "../../../lib/dates";
import { formatPoints } from "../../../lib/money";
import { useAdjustments } from "../../adjustments/api";
import { StatusBadge } from "../../adjustments/components/StatusBadge";
import type { Settings } from "../../auth/me";
import { useWalletI18n as useI18n } from "../i18n";
import { sourceLabel } from "../labels";
import type { Sources } from "../statement";

const DECIDED_SHOWN = 3;

// What needs attention for this member: their requests waiting for a second person. It comes
// before Activity in the page (first on one column, top of the rail on wide screens).
export function PendingCard({ userId }: { userId: string }) {
  const { t } = useI18n();
  const pending = useAdjustments("pending", userId);
  const waiting = pending.data?.length ?? 0;
  return (
    <Card className="grid gap-3">
      <CardTitle className="flex items-center justify-between gap-2">
        {t("wallet.waiting")}
        {waiting > 0 && (
          <Pill tone="warn" aria-label={t("wallet.waitingPill", { n: waiting })}>
            {waiting}
          </Pill>
        )}
      </CardTitle>
      {pending.isPending ? (
        <Skeleton className="h-24 rounded-control" />
      ) : pending.isError ? (
        <p className="m-0 text-sm text-red">{t("query.error")}</p>
      ) : waiting === 0 ? (
        <p className="m-0 text-sm text-muted">{t("wallet.noneWaiting")}</p>
      ) : (
        pending.data.map((a) => (
          <div key={a.id} className="grid gap-1.5 rounded-nested border border-line bg-raised p-3">
            <span className="flex items-baseline justify-between gap-2">
              {/* Not in the wallet yet: ink, not the green of a real gain. */}
              <Points value={a.amount} signed className="text-ink" />
              <StatusBadge status="pending" />
            </span>
            <span className="text-ink-2">{a.reason}</span>
            <small className="text-xs text-muted">
              {t("wallet.requestedBy", { who: a.requested_by, when: formatVientiane(a.requested_at) })}
            </small>
            <Link
              to="/adjustments/$adjustmentId"
              params={{ adjustmentId: a.id }}
              className="inline-flex min-h-6 items-center text-sm font-semibold underline underline-offset-4"
            >
              {t("wallet.review")}
            </Link>
          </div>
        ))
      )}
    </Card>
  );
}

// After Activity: where the points came from (G), recent staff decisions, and the rules staff are
// asked about. Sticky on wide screens, scrolling inside itself when taller than the window.
export function MemberRail({
  userId,
  settings,
  src,
  refunds,
}: {
  userId: string;
  settings: Settings;
  src: Sources | null;
  refunds: number;
}) {
  const { t } = useI18n();
  // The newest few of each: the shown ones are the newest of the two lists merged.
  const approved = useAdjustments("approved", userId, DECIDED_SHOWN);
  const rejected = useAdjustments("rejected", userId, DECIDED_SHOWN);
  const decided = [...(approved.data ?? []), ...(rejected.data ?? [])]
    .sort((a, b) => (b.decided_at ?? b.requested_at).localeCompare(a.decided_at ?? a.requested_at))
    .slice(0, DECIDED_SHOWN);
  return (
    <div className="grid content-start gap-4 lg:sticky lg:top-20 lg:max-h-[calc(100dvh-6rem)] lg:overflow-y-auto">
      {src && src.total > 0 && <SourcesCard src={src} refunds={refunds} />}

      {decided.length > 0 && (
        <Card className="grid gap-3">
          <CardTitle>{t("wallet.recentStaff")}</CardTitle>
          {decided.map((a) => (
            <Link
              key={a.id}
              to="/adjustments/$adjustmentId"
              params={{ adjustmentId: a.id }}
              className="grid gap-1 rounded-nested border border-line bg-raised p-3 hover:bg-hover"
            >
              <span className="flex items-baseline justify-between gap-2">
                {/* A rejected request never reached the wallet: ink, struck through. */}
                <Points value={a.amount} signed className={a.status === "rejected" ? "text-muted line-through" : undefined} />
                <StatusBadge status={a.status} />
              </span>
              <small className="text-xs text-muted">
                {a.reason} ·{" "}
                {t(a.status === "rejected" ? "wallet.rejectedBy" : "wallet.decidedBy", {
                  who: a.decided_by ?? "—",
                  when: formatVientiane(a.decided_at ?? a.requested_at),
                })}
              </small>
            </Link>
          ))}
        </Card>
      )}

      <Card className="grid gap-3">
        <CardTitle>{t("wallet.rules")}</CardTitle>
        <dl className="m-0 grid grid-cols-[auto_1fr] gap-x-4 gap-y-2 text-sm">
          <dt className="text-muted">{t("wallet.rule.value")}</dt>
          <dd className="num m-0 text-right">{t("wallet.rule.valueText", { lak: settings.point_value_lak })}</dd>
          <dt className="text-muted">{t("wallet.rule.lock")}</dt>
          <dd className="m-0 text-right">{t("wallet.rule.lockText", { n: settings.lock_days })}</dd>
          <dt className="text-muted">{t("wallet.rule.second")}</dt>
          <dd className="num m-0 text-right">{t("wallet.rule.secondText", { n: formatPoints(settings.approval_threshold) })}</dd>
        </dl>
      </Card>
    </div>
  );
}

// Greys only (status colours are taken), so the third slice is striped and the fourth dotted (a
// plain pale grey would vanish on the card), and every slice is also named with its points and
// share in the list; the ring itself is decoration for that list.
const SLICES = [
  { stroke: "var(--ink)", swatch: "bg-ink" },
  { stroke: "var(--muted)", swatch: "bg-muted" },
  {
    stroke: "url(#src-stripes)",
    swatch:
      "bg-[repeating-linear-gradient(-45deg,var(--muted),var(--muted)_2px,transparent_2px,transparent_4px)] border border-muted",
  },
  {
    stroke: "url(#src-dots)",
    swatch: "bg-[radial-gradient(var(--muted)_1px,transparent_1.2px)] bg-size-[3px_3px] border border-muted",
  },
];

function SourcesCard({ src, refunds }: { src: Sources; refunds: number }) {
  const { t } = useI18n();
  const R = 52;
  const C = 2 * Math.PI * R;
  const gap = src.parts.length > 1 ? 3 : 0;
  let offset = 0;
  const pct = (n: number) => `${Math.round((n / src.total) * 100)}%`;
  const parts = [
    src.earned ? `${t("wallet.part.earned")} ${formatPoints(src.earned)}` : "",
    src.staff ? `${t("wallet.part.staff")} ${formatPoints(src.staff)}` : "",
  ]
    .filter(Boolean)
    .join(" + ");
  return (
    <Card className="grid gap-3">
      <CardTitle>{t("wallet.sources")}</CardTitle>
      {/* Stacked: the rail is 320px, too narrow for long names (Lao especially) beside the ring. */}
      <div className="grid gap-4">
        <div className="relative size-[132px] justify-self-center">
          <svg viewBox="0 0 132 132" aria-hidden className="size-full -rotate-90">
            <defs>
              <pattern id="src-stripes" width="5" height="5" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
                <rect width="5" height="5" fill="var(--surface)" />
                <rect width="2" height="5" fill="var(--muted)" />
              </pattern>
              <pattern id="src-dots" width="4" height="4" patternUnits="userSpaceOnUse">
                <rect width="4" height="4" fill="var(--surface)" />
                <circle cx="2" cy="2" r="1.2" fill="var(--muted)" />
              </pattern>
            </defs>
            {src.parts.map((p, k) => {
              const len = (p.points / src.total) * C;
              const el = (
                <circle
                  key={p.key}
                  cx={66}
                  cy={66}
                  r={R}
                  fill="none"
                  stroke={SLICES[k]?.stroke}
                  strokeWidth={18}
                  strokeDasharray={`${Math.max(len - gap, 1)} ${C}`}
                  strokeDashoffset={-offset}
                />
              );
              offset += len;
              return el;
            })}
          </svg>
          <span className="absolute inset-0 grid place-content-center text-center">
            <b className="num text-lg leading-tight">{formatPoints(src.total)}</b>
            <small className="text-xs text-muted">{t("wallet.pointsIn")}</small>
          </span>
        </div>
        <ul className="m-0 grid w-full list-none gap-2 p-0 text-sm">
          {src.parts.map((p, k) => (
            <li key={p.key} className="grid grid-cols-[auto_minmax(0,1fr)_auto] items-center gap-x-2">
              <span aria-hidden className={`size-2.5 rounded-pill ${SLICES[k]?.swatch}`} />
              <span className="min-w-0 text-ink-2">{sourceLabel(t, p.key)}</span>
              <b className="num font-semibold">{formatPoints(p.points)}</b>
              <small className="num col-start-2 text-xs text-muted">
                {pct(p.points)} {t("wallet.ofTotal")}
              </small>
            </li>
          ))}
        </ul>
      </div>
      <p className="m-0 text-xs text-muted">
        {t("wallet.srcNote", { parts, t: formatPoints(src.total) })}
        {refunds > 0 && t("wallet.srcRefund", { r: formatPoints(refunds) })}
      </p>
    </Card>
  );
}
