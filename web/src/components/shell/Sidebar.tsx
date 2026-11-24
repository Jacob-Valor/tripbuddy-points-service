import { Link } from "@tanstack/react-router";
import {
  ArrowUpDown,
  Bell,
  BookOpen,
  ExternalLink,
  FileText,
  LayoutGrid,
  type LucideIcon,
  PanelLeftClose,
  PanelLeftOpen,
  Power,
  Wallet,
} from "lucide-react";
import { Tooltip } from "radix-ui";
import { type ReactNode, useEffect, useState } from "react";
import { useOpenAlerts } from "../../features/alerts/api";
import { useAuth } from "../../features/auth/SessionProvider";
import { can } from "../../features/auth/session";
import { useKillSwitches } from "../../features/kill-switches/api";
import { usePendingAdjustments } from "../../features/overview/api";
import { useRecentWallets } from "../../features/wallets/recent";
import { agoParts } from "../../lib/ago";
import { cn } from "../../lib/cn";
import { config } from "../../lib/config";
import { type Translate, useI18n } from "../../lib/i18n";
import { RUNBOOK_URL } from "../../lib/links";
import { type NavCount, type NavIcon, type NavItem, visibleNav } from "./nav";
import type { SidebarMode } from "./useSidebarMode";

const icons: Record<NavIcon, LucideIcon> = {
  overview: LayoutGrid,
  alerts: Bell,
  adjustments: ArrowUpDown,
  wallets: Wallet,
  reports: FileText,
  switches: Power,
};

type Props = {
  mode: SidebarMode;
  open: boolean;
  onNavigate: () => void;
  canCollapse: boolean;
  collapsed: boolean;
  onToggleCollapse: () => void;
};

// Navigation first, then what staff reach for (recent wallets, runbooks), then the state of the
// service and who is signed in. In the rail only icons, counts and status dots remain; names show
// on hover and keyboard focus.
export function Sidebar({ mode, open, onNavigate, canCollapse, collapsed, onToggleCollapse }: Props) {
  const { session } = useAuth();
  const { t } = useI18n();
  const rail = mode === "rail";
  const reads = can(session, "bp.read");
  const alerts = useOpenAlerts({ enabled: reads });
  const pending = usePendingAdjustments({ enabled: reads });
  const switches = useKillSwitches({ enabled: reads });
  const recent = useRecentWallets().slice(0, 3);
  const env = config().environment;
  const counts: Record<NavCount, number> = {
    alerts: alerts.data?.length ?? 0,
    pending: pending.data?.length ?? 0,
    off: switches.data?.filter((s) => s.off).length ?? 0,
  };

  return (
    <aside
      id="sidebar"
      className={cn(
        "flex min-h-0 flex-col gap-5 border-r border-line bg-surface py-4",
        rail ? "items-center px-0" : "px-3",
        mode === "drawer" &&
          "fixed inset-y-0 left-0 z-40 w-64 shadow-pop transition-transform duration-200 ease-out motion-reduce:transition-none",
        mode === "drawer" && !open && "invisible -translate-x-full",
        mode !== "drawer" && "sticky top-(--env-h) h-[calc(100dvh-var(--env-h))]",
      )}
    >
      <div className={cn("flex items-center gap-3", rail ? "justify-center" : "px-2 py-1")}>
        <span className="relative grid size-9 shrink-0 place-items-center rounded-control bg-brand-tile shadow-[inset_0_0_0_1px_var(--line-strong)]">
          <img src="/brand-t.png" alt="" className="size-6" />
          <span className="absolute -right-1 -bottom-1 size-3 rounded-pill border-2 border-surface bg-accent" />
        </span>
        {!rail && (
          <>
            <span className="grid min-w-0 flex-1">
              <b className="text-lg leading-tight">Buddy Point</b>
              <small className="text-xs text-muted">{t("app.console")}</small>
            </span>
            {env !== "prod" && (
              <span className="rounded-nested bg-orange-bg px-1.5 py-0.5 text-2xs font-bold tracking-wider text-orange">
                {env.toUpperCase()}
              </span>
            )}
          </>
        )}
      </div>

      <Tooltip.Provider delayDuration={200}>
        <div className={cn("flex min-h-0 flex-1 flex-col gap-5 overflow-y-auto", rail && "items-center")}>
          <nav aria-label={t("app.console")} className={cn("grid gap-5", rail && "justify-items-center")}>
            {visibleNav(session).map((g) => (
              <div key={g.key} className={cn("grid gap-0.5", rail && "justify-items-center")}>
                {rail ? (
                  <span aria-hidden className="mb-1 h-px w-6 bg-line" />
                ) : (
                  <div className="px-2 pb-1 text-2xs font-semibold tracking-wider text-muted uppercase">
                    {t(`nav.group.${g.key}`)}
                  </div>
                )}
                {g.items.map((item) => (
                  <NavLink
                    key={item.to}
                    item={item}
                    rail={rail}
                    count={item.count ? counts[item.count] : 0}
                    onNavigate={onNavigate}
                  />
                ))}
              </div>
            ))}
          </nav>

          {!rail && reads && recent.length > 0 && (
            <nav aria-label={t("sidebar.recent")} className="grid gap-0.5">
              <div className="px-2 pb-1 text-2xs font-semibold tracking-wider text-muted uppercase">{t("sidebar.recent")}</div>
              {recent.map((id) => (
                <Link
                  key={id}
                  to="/wallets/$userId"
                  params={{ userId: id }}
                  onClick={onNavigate}
                  className="mono flex h-8 items-center gap-3 truncate rounded-control px-2 text-xs text-ink-2 hover:bg-hover hover:text-ink data-[status=active]:bg-active-nav data-[status=active]:text-ink"
                >
                  <Wallet aria-hidden className="size-3.5 shrink-0 text-muted" />
                  <span className="truncate">{id}</span>
                </Link>
              ))}
            </nav>
          )}
        </div>

        <div className={cn("grid gap-2", rail && "justify-items-center")}>
          <Tip label={`${t("sidebar.runbooks")} ${t("sidebar.newTab")}`} show={rail}>
            <a
              href={RUNBOOK_URL}
              target="_blank"
              rel="noopener noreferrer"
              aria-label={rail ? `${t("sidebar.runbooks")} ${t("sidebar.newTab")}` : undefined}
              className={cn(
                "flex items-center gap-3 rounded-control text-sm text-ink-2 hover:bg-hover hover:text-ink [&_svg]:shrink-0",
                rail ? "size-10 justify-center" : "h-9 px-2",
              )}
            >
              <BookOpen aria-hidden className="size-[18px]" />
              {!rail && (
                <>
                  <span>{t("sidebar.runbooks")}</span>
                  <span className="sr-only">{t("sidebar.newTab")}</span>
                  <ExternalLink aria-hidden className="ml-auto size-3.5 text-muted" />
                </>
              )}
            </a>
          </Tip>
          {reads && <StatusLine rail={rail} open={alerts.data?.length} failed={alerts.isError} at={alerts.dataUpdatedAt} />}
        </div>
      </Tooltip.Provider>

      <div
        className={cn("-mb-4 flex items-center gap-2.5 border-t border-line py-3", rail ? "w-full flex-col px-0" : "-mx-3 px-5")}
      >
        <span
          aria-hidden
          className="grid size-8 shrink-0 place-items-center rounded-pill border border-line bg-raised text-sm font-bold"
        >
          {(session?.subject ?? "?").slice(0, 1).toUpperCase()}
        </span>
        {!rail && (
          <span className="grid min-w-0 flex-1">
            <b className="truncate text-sm">{session?.subject}</b>
            <small className="text-xs text-muted">{t("sidebar.permissions", { n: session?.permissions.length ?? 0 })}</small>
          </span>
        )}
        {canCollapse && (
          <button
            type="button"
            onClick={onToggleCollapse}
            aria-label={collapsed ? t("sidebar.expand") : t("sidebar.collapse")}
            title={collapsed ? t("sidebar.expand") : t("sidebar.collapse")}
            className="grid size-8 shrink-0 place-items-center rounded-control text-muted hover:bg-hover hover:text-ink [&_svg]:size-4"
          >
            {collapsed ? <PanelLeftOpen aria-hidden /> : <PanelLeftClose aria-hidden />}
          </button>
        )}
      </div>
    </aside>
  );
}

function NavLink({ item, rail, count, onNavigate }: { item: NavItem; rail: boolean; count: number; onNavigate: () => void }) {
  const { t } = useI18n();
  const Icon = icons[item.icon];
  const label = t(item.key);
  const badge =
    item.count === "alerts" ? "bg-red text-on-red" : item.count === "off" ? "bg-red-bg text-red" : "bg-orange-bg text-orange";
  const countText = item.count === "off" && !rail ? t("ks.offCount", { n: count }) : String(count);
  return (
    <Tip label={label} detail={count ? countDetail(t, item.count, count) : undefined} show={rail}>
      <Link
        to={item.to}
        activeOptions={{ exact: item.to === "/" }}
        onClick={onNavigate}
        aria-label={rail ? label : undefined}
        className={cn(
          "relative flex items-center gap-3 rounded-control text-base text-ink-2 hover:bg-hover hover:text-ink",
          "data-[status=active]:bg-active-nav data-[status=active]:font-semibold data-[status=active]:text-ink",
          rail ? "size-10 justify-center" : "h-9 px-2",
        )}
      >
        <Icon aria-hidden className="size-[18px] shrink-0" />
        {!rail && <span>{label}</span>}
        {count > 0 && (
          <span
            className={cn(
              "num grid place-items-center rounded-pill font-bold",
              badge,
              rail
                ? "absolute -top-1 -right-1 h-4 min-w-4 px-1 text-2xs"
                : "ml-auto h-5 min-w-5 px-1.5 text-2xs whitespace-nowrap",
            )}
          >
            {countText}
          </span>
        )}
      </Link>
    </Tip>
  );
}

function countDetail(t: Translate, kind: NavCount | undefined, n: number): string {
  if (kind === "alerts") return t("sidebar.tip.alerts", { n });
  if (kind === "off") return t("sidebar.tip.off", { n });
  return t("sidebar.tip.pending", { n });
}

// "1 alert open · checked 20 s ago" / "All clear". Refreshes the "ago" every 10 s.
function StatusLine({ rail, open, failed, at }: { rail: boolean; open: number | undefined; failed: boolean; at: number }) {
  const { t } = useI18n();
  const [now, setNow] = useState(Date.now);
  useEffect(() => {
    const id = setInterval(() => setNow(Date.now()), 10_000);
    return () => clearInterval(id);
  }, []);
  if (open === undefined && !failed) return null;
  const ago = agoParts(now - at);
  const checked = t("sidebar.checked", { ago: t(`time.ago.${ago.unit}`, { n: ago.n }) });
  const tone = failed ? "bg-muted" : open ? "bg-red" : "bg-green";
  const text = failed
    ? t("sidebar.statusUnknown")
    : open
      ? open === 1
        ? t("sidebar.alertsOpenOne")
        : t("sidebar.alertsOpenMany", { n: open })
      : t("overview.allClearTitle");
  return (
    <Tip label={text} detail={failed ? undefined : checked} show={rail}>
      <Link
        to="/alerts"
        aria-label={rail ? `${text}. ${failed ? "" : checked}` : undefined}
        className={cn(
          "flex items-center gap-2 rounded-control border border-line bg-raised text-xs text-ink-2 hover:bg-hover",
          rail ? "size-10 justify-center" : "min-h-9 px-2.5 py-2",
        )}
      >
        <span aria-hidden className={cn("size-2 shrink-0 rounded-pill", tone)} />
        {!rail && (
          <span>
            <b className="font-semibold text-ink">{text}</b>
            {!failed && <> · {checked}</>}
          </span>
        )}
      </Link>
    </Tip>
  );
}

// A tooltip only in the rail, where names are hidden; elsewhere the child shows its own name.
function Tip({ label, detail, show, children }: { label: string; detail?: string; show: boolean; children: ReactNode }) {
  if (!show) return <>{children}</>;
  return (
    <Tooltip.Root>
      <Tooltip.Trigger asChild>{children}</Tooltip.Trigger>
      <Tooltip.Portal>
        <Tooltip.Content
          side="right"
          sideOffset={8}
          className="z-50 grid max-w-60 rounded-nested bg-ink px-2.5 py-1.5 text-xs font-semibold text-surface shadow-pop"
        >
          {label}
          {detail && <span className="font-normal opacity-75">{detail}</span>}
        </Tooltip.Content>
      </Tooltip.Portal>
    </Tooltip.Root>
  );
}
