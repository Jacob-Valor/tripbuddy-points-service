import { Link } from "@tanstack/react-router";
import { ArrowUpDown, Bell, ExternalLink, type LucideIcon, Power } from "lucide-react";
import type { ReactNode } from "react";
import { QueryState } from "../../../components/QueryState";
import { Card } from "../../../components/ui/card";
import { Pill } from "../../../components/ui/pill";
import { Skeleton } from "../../../components/ui/skeleton";
import { cn } from "../../../lib/cn";
import { formatVientiane } from "../../../lib/dates";
import { useI18n } from "../../../lib/i18n";
import { useAdjustments } from "../../adjustments/api";
import { AdjustmentTable } from "../../adjustments/components/AdjustmentTable";
import { type Alert, useOpenAlerts } from "../../alerts/api";
import { useKillSwitches } from "../../kill-switches/api";
import { usePendingAdjustments } from "../api";

export const RUNBOOK_URL = "https://github.com/paperplanehq/tripbuddy-points-service/blob/main/ops/monitor.md";

// The first screen answers "is anything wrong?" (AdminDashboard §4.5, spec §7).
export function OverviewCards() {
  const { t } = useI18n();
  const alerts = useOpenAlerts();
  const pending = usePendingAdjustments();
  const switches = useKillSwitches();
  const latest = useAdjustments();
  return (
    <>
      <QueryState query={alerts} skeleton={<Skeleton className="h-36 w-full rounded-card" />}>
        {(open) => <StatusCard open={open} checkedAt={alerts.dataUpdatedAt} />}
      </QueryState>
      <div className="grid gap-4 sm:grid-cols-3">
        <Tile
          icon={Bell}
          label={t("overview.openAlerts")}
          to="/alerts"
          n={alerts.data?.length}
          failed={alerts.isError}
          tone="bad"
        />
        <Tile
          icon={ArrowUpDown}
          label={t("overview.pending")}
          to="/adjustments"
          n={pending.data?.length}
          failed={pending.isError}
          tone="warn"
        />
        <Tile
          icon={Power}
          label={t("overview.switchesOff")}
          to="/kill-switches"
          n={switches.data?.filter((s) => s.off).length}
          failed={switches.isError}
          tone="bad"
        />
      </div>
      <section className="grid gap-3">
        <div className="flex items-baseline justify-between gap-3">
          <h2 className="m-0 text-lg font-semibold">{t("overview.latest")}</h2>
          <Link
            to="/adjustments"
            className="inline-flex min-h-6 items-center text-sm font-semibold text-ink-2 underline underline-offset-4 hover:text-ink"
          >
            {t("overview.seeAll")}
          </Link>
        </div>
        <QueryState query={latest} skeleton={<Skeleton className="h-60 w-full rounded-card" />}>
          {(rows) => <AdjustmentTable rows={rows.slice(0, 5)} loading={false} />}
        </QueryState>
      </section>
    </>
  );
}

function StatusCard({ open, checkedAt }: { open: Alert[]; checkedAt: number }) {
  const { t } = useI18n();
  const checked = t("overview.checked", { time: formatVientiane(new Date(checkedAt).toISOString()) });
  if (open.length === 0) {
    return (
      <Card className="flex items-center gap-4">
        <img src="/buddy-happy.png" alt="" width={56} height={60} className="shrink-0" />
        <div className="grid flex-1 gap-0.5">
          <h2 className="m-0 text-lg font-semibold">{t("overview.allClearTitle")}</h2>
          <p className="m-0 text-sm text-muted">{t("overview.allClear")}</p>
        </div>
        <small className="text-xs text-muted max-[600px]:hidden">{checked}</small>
      </Card>
    );
  }
  return (
    <Card className="grid gap-4">
      <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
        <span aria-hidden className="size-2.5 rounded-pill bg-red" />
        <h2 className="m-0 flex-1 text-lg font-semibold">
          {open.length === 1 ? t("overview.attentionOne") : t("overview.attentionMany", { n: open.length })}
        </h2>
        <small className="text-xs text-muted max-[600px]:basis-full max-[600px]:pl-5">{checked}</small>
      </div>
      <ul className="m-0 grid list-none gap-2 p-0">
        {open.map((a) => (
          <li
            key={a.id}
            className="flex flex-wrap items-center gap-x-4 gap-y-3 rounded-control border border-line bg-raised px-4 py-3"
          >
            <Pill tone={a.severity === "P1" ? "bad" : "warn"} dot={false}>
              {a.severity}
            </Pill>
            <div className="grid min-w-0 flex-1 basis-60 gap-0.5">
              <b className="text-base">{a.summary}</b>
              <span className="text-sm text-muted">
                {t("alerts.rule")} <span className="mono text-ink-2">{a.rule}</span> · {t("alerts.opened")}{" "}
                {formatVientiane(a.opened_at ?? "")} · {a.acked_by ? `${t("alerts.acked")} ${a.acked_by}` : t("overview.noAck")}
              </span>
            </div>
            <a
              href={RUNBOOK_URL}
              target="_blank"
              rel="noopener noreferrer"
              className="inline-flex h-8 items-center gap-1.5 rounded-control border border-line-strong bg-surface px-3 text-sm font-semibold hover:bg-hover [&_svg]:size-3.5"
            >
              {t("overview.runbook")}
              <ExternalLink aria-hidden />
            </a>
          </li>
        ))}
      </ul>
    </Card>
  );
}

function Tile({
  icon: Icon,
  label,
  to,
  n,
  failed,
  tone,
}: {
  icon: LucideIcon;
  label: string;
  to: string;
  n: number | undefined;
  failed: boolean;
  tone: "bad" | "warn";
}): ReactNode {
  return (
    <Link
      to={to}
      className="grid gap-2 rounded-card border border-line bg-surface p-4 shadow-card transition-transform duration-100 hover:bg-raised active:scale-[.99] md:p-5"
    >
      <span className="flex items-center gap-2 text-sm text-muted [&_svg]:size-4">
        <Icon aria-hidden />
        {label}
      </span>
      {n === undefined && failed ? (
        <span className="text-3xl font-bold text-muted">—</span>
      ) : n === undefined ? (
        <Skeleton className="h-10 w-12" />
      ) : (
        <span className={cn("num text-3xl font-bold", n > 0 && (tone === "bad" ? "text-red" : "text-orange"))}>{n}</span>
      )}
    </Link>
  );
}
