import { Link } from "@tanstack/react-router";
import { ArrowUpDown, Bell, FileText, LayoutGrid, type LucideIcon, Power, Wallet } from "lucide-react";
import { Tooltip } from "radix-ui";
import { useOpenAlerts } from "../../features/alerts/api";
import { useAuth } from "../../features/auth/SessionProvider";
import { can } from "../../features/auth/session";
import { usePendingAdjustments } from "../../features/overview/api";
import { cn } from "../../lib/cn";
import { useI18n } from "../../lib/i18n";
import { type NavIcon, type NavItem, visibleNav } from "./nav";

const icons: Record<NavIcon, LucideIcon> = {
  overview: LayoutGrid,
  alerts: Bell,
  adjustments: ArrowUpDown,
  wallets: Wallet,
  reports: FileText,
  switches: Power,
};

// Three widths (spec §3): ≥1100 full, 601–1099 icon rail, ≤600 a drawer that AppShell slides in.
const rail = "min-[601px]:max-[1099px]:sr-only";

export function Sidebar({ open, onNavigate }: { open: boolean; onNavigate: () => void }) {
  const { session } = useAuth();
  const { t } = useI18n();
  const reads = can(session, "bp.read");
  const alerts = useOpenAlerts({ enabled: reads });
  const pending = usePendingAdjustments({ enabled: reads });
  const counts = {
    alerts: alerts.data?.length ?? 0,
    pending: pending.data?.length ?? 0,
  };
  return (
    <aside
      id="sidebar"
      className={cn(
        "flex flex-col gap-6 border-r border-line bg-surface px-3 py-4",
        "max-[600px]:fixed max-[600px]:inset-y-0 max-[600px]:left-0 max-[600px]:z-40 max-[600px]:w-64 max-[600px]:shadow-pop max-[600px]:transition-transform max-[600px]:duration-200 max-[600px]:ease-out motion-reduce:transition-none",
        !open && "max-[600px]:invisible max-[600px]:-translate-x-full",
      )}
    >
      <div className="flex items-center gap-3 px-2 py-1 min-[601px]:max-[1099px]:justify-center min-[601px]:max-[1099px]:px-0">
        <span className="relative grid size-9 shrink-0 place-items-center rounded-control bg-brand-tile shadow-[inset_0_0_0_1px_var(--line-strong)]">
          <img src="/brand-t.png" alt="" className="size-6" />
          <span className="absolute -right-1 -bottom-1 size-3 rounded-pill border-2 border-surface bg-accent" />
        </span>
        <span className={cn("grid", rail)}>
          <b className="text-lg leading-tight">Buddy Point</b>
          <small className="text-xs text-muted">{t("app.console")}</small>
        </span>
      </div>
      <Tooltip.Provider delayDuration={200}>
        <nav aria-label={t("app.console")} className="grid gap-5">
          {visibleNav(session).map((g) => (
            <div key={g.key} className="grid gap-0.5">
              <div className={cn("px-2 pb-1 text-2xs font-semibold tracking-wider text-muted uppercase", rail)}>
                {t(`nav.group.${g.key}`)}
              </div>
              {g.items.map((item) => (
                <NavLink key={item.to} item={item} count={item.count && counts[item.count]} onNavigate={onNavigate} />
              ))}
            </div>
          ))}
        </nav>
      </Tooltip.Provider>
    </aside>
  );
}

function NavLink({ item, count, onNavigate }: { item: NavItem; count?: number; onNavigate: () => void }) {
  const { t } = useI18n();
  const Icon = icons[item.icon];
  const hot = item.count === "alerts";
  return (
    <Tooltip.Root>
      <Tooltip.Trigger asChild>
        <Link
          to={item.to}
          activeOptions={{ exact: item.to === "/" }}
          onClick={onNavigate}
          className={cn(
            "relative flex h-9 items-center gap-3 rounded-control px-2 text-base text-ink-2 hover:bg-hover hover:text-ink",
            "data-[status=active]:bg-active-nav data-[status=active]:font-semibold data-[status=active]:text-ink",
            "min-[601px]:max-[1099px]:size-10 min-[601px]:max-[1099px]:justify-center min-[601px]:max-[1099px]:justify-self-center min-[601px]:max-[1099px]:px-0",
          )}
        >
          <Icon aria-hidden className="size-[18px] shrink-0" />
          <span className={rail}>{t(item.key)}</span>
          {count ? (
            <span
              className={cn(
                "num ml-auto grid h-5 min-w-5 place-items-center rounded-pill px-1.5 text-2xs font-bold",
                hot ? "bg-red text-on-red" : "bg-orange-bg text-orange",
                "min-[601px]:max-[1099px]:absolute min-[601px]:max-[1099px]:-top-1 min-[601px]:max-[1099px]:-right-1",
              )}
            >
              {count}
            </span>
          ) : null}
        </Link>
      </Tooltip.Trigger>
      <Tooltip.Portal>
        <Tooltip.Content
          side="right"
          sideOffset={8}
          className="z-50 rounded-nested bg-ink px-2 py-1 text-xs font-semibold text-surface max-[600px]:hidden min-[1100px]:hidden"
        >
          {t(item.key)}
        </Tooltip.Content>
      </Tooltip.Portal>
    </Tooltip.Root>
  );
}
