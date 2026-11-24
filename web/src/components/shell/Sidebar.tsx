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
import { type ReactNode, useEffect, useId, useRef, useState } from "react";
import { LIST_LIMIT } from "../../features/adjustments/status";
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
import { GOTO_KEYS } from "./goto";
import { type NavCount, type NavIcon, type NavItem, visibleNav } from "./nav";
import { type CountState, countText, type SidebarStatus, sidebarStatus } from "./status";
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

type Query = { isSuccess: boolean; isError: boolean; dataUpdatedAt: number };
// A count is known only once its query succeeded; a failed refetch marks it unknown again.
const countOf = (q: Query, n: number): CountState => ({ n: q.isSuccess ? n : undefined, failed: q.isError, at: q.dataUpdatedAt });

// Lao clusters break apart with letter-spacing, so the group labels drop it in Lao.
const groupLabel =
  "px-2 pb-1 text-2xs font-semibold tracking-wider text-muted uppercase [html:lang(lo)_&]:text-xs [html:lang(lo)_&]:tracking-normal";

// Navigation first, then what staff reach for (recent wallets, runbooks), then the state of the
// service and who is signed in. In the rail only icons, counts and status dots remain; names show
// on hover and keyboard focus. On phones it is a modal drawer (AppShell makes the page inert).
export function Sidebar({ mode, open, onNavigate, canCollapse, collapsed, onToggleCollapse }: Props) {
  const { session } = useAuth();
  const { t } = useI18n();
  const rail = mode === "rail";
  const drawer = mode === "drawer";
  const reads = can(session, "bp.read");
  const alerts = useOpenAlerts({ enabled: reads });
  const pending = usePendingAdjustments({ enabled: reads });
  const switches = useKillSwitches({ enabled: reads });
  const recent = useRecentWallets().slice(0, 3);
  const env = config().environment;
  // The scroll box fades its bottom edge only when the list really runs on below it (a fade on a
  // list that fits would dim the last row's focus ring for nothing).
  const scroller = useRef<HTMLDivElement>(null);
  const [overflows, setOverflows] = useState(false);
  useEffect(() => {
    const el = scroller.current;
    if (!el) return;
    const check = () => setOverflows(el.scrollHeight > el.clientHeight + 1);
    const ro = new ResizeObserver(check);
    ro.observe(el);
    for (const child of el.children) ro.observe(child);
    return () => ro.disconnect();
  }, []);
  const counts: Record<NavCount, CountState> = {
    alerts: countOf(alerts, alerts.data?.length ?? 0),
    pending: countOf(pending, pending.data?.length ?? 0),
    off: countOf(switches, switches.data?.filter((s) => s.off).length ?? 0),
  };

  return (
    <aside
      id="sidebar"
      {...(drawer && open ? { role: "dialog", "aria-modal": true, "aria-label": t("sidebar.menu") } : {})}
      className={cn(
        "flex min-h-0 flex-col gap-5 border-r border-line bg-surface py-4",
        rail ? "items-center px-0" : "px-3",
        // Under the environment strip, so DEV stays visible; it slides out before turning invisible.
        drawer &&
          "fixed top-(--env-h) bottom-0 left-0 z-40 w-64 shadow-pop transition-[transform,visibility] duration-200 ease-out motion-reduce:transition-none",
        drawer && !open && "invisible -translate-x-full",
        !drawer && "sticky top-(--env-h) h-[calc(100dvh-var(--env-h))]",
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
        {/* Padding inside the scroll box keeps focus rings whole. */}
        <div
          ref={scroller}
          className={cn(
            "-my-1 flex min-h-0 flex-1 flex-col gap-5 overflow-y-auto py-1",
            overflows && "[mask-image:linear-gradient(to_bottom,#000_calc(100%-16px),transparent)]",
            rail ? "items-center px-1" : "-mx-3 px-3",
          )}
        >
          <nav
            aria-label={t("app.console")}
            className={cn("grid gap-5 [@media(max-height:620px)]:gap-3", rail && "justify-items-center")}
          >
            {visibleNav(session).map((g) => (
              <div key={g.key} className={cn("grid gap-0.5", rail && "justify-items-center")}>
                {rail ? (
                  <span aria-hidden className="mb-1 h-px w-6 bg-line" />
                ) : (
                  // Very short windows drop the group names (the gaps still group the links), so
                  // Kill switches stays in view.
                  <div className={cn(groupLabel, "[@media(max-height:559px)]:hidden")}>{t(`nav.group.${g.key}`)}</div>
                )}
                {g.items.map((item) => (
                  <NavLink
                    key={item.to}
                    item={item}
                    rail={rail}
                    drawer={drawer}
                    count={item.count ? counts[item.count] : undefined}
                    onNavigate={onNavigate}
                  />
                ))}
              </div>
            ))}
          </nav>

          {!rail && reads && recent.length > 0 && (
            // Short windows keep room for the navigation: one recent wallet under 760px tall, none
            // under 600px.
            <nav aria-label={t("sidebar.recent")} className="grid gap-0.5 [@media(max-height:599px)]:hidden">
              <div className={groupLabel}>{t("sidebar.recent")}</div>
              {recent.map((id, i) => (
                <Link
                  key={id}
                  to="/wallets/$userId"
                  params={{ userId: id }}
                  onClick={onNavigate}
                  className={cn(
                    // Not yellow: the Wallets item is the one active page; the open wallet only reads bolder.
                    "mono flex items-center gap-3 truncate rounded-control px-2 text-xs text-ink-2 hover:bg-hover hover:text-ink data-[status=active]:font-semibold data-[status=active]:text-ink",
                    drawer ? "min-h-11" : "h-8",
                    i > 0 && "[@media(max-height:760px)]:hidden",
                  )}
                >
                  <Wallet aria-hidden className="size-3.5 shrink-0 text-muted" />
                  <span className="truncate">{id}</span>
                </Link>
              ))}
            </nav>
          )}
        </div>

        {/* Under 760px tall, Runbooks shrinks to an icon beside the status line: one row, not two. */}
        <div
          className={cn(
            "grid gap-2",
            rail
              ? "justify-items-center"
              : "[@media(max-height:760px)]:grid-cols-[auto_minmax(0,1fr)] [@media(max-height:760px)]:items-center",
          )}
        >
          <Tip label={`${t("sidebar.runbooks")} ${t("sidebar.newTab")}`} show={rail}>
            <a
              href={RUNBOOK_URL}
              target="_blank"
              rel="noopener noreferrer"
              aria-label={`${t("sidebar.runbooks")} ${t("sidebar.newTab")}`}
              title={rail ? undefined : t("sidebar.runbooks")}
              className={cn(
                "flex items-center gap-3 rounded-control text-sm text-ink-2 hover:bg-hover hover:text-ink [&_svg]:shrink-0",
                rail
                  ? "size-10 justify-center"
                  : cn(
                      "px-2 [@media(max-height:760px)]:w-10 [@media(max-height:760px)]:justify-center [@media(max-height:760px)]:px-0",
                      drawer ? "min-h-11" : "h-9",
                    ),
              )}
            >
              <BookOpen aria-hidden className="size-[18px]" />
              {!rail && (
                <>
                  <span aria-hidden className="[@media(max-height:760px)]:hidden">
                    {t("sidebar.runbooks")}
                  </span>
                  <ExternalLink aria-hidden className="ml-auto size-3.5 text-muted [@media(max-height:760px)]:hidden" />
                </>
              )}
            </a>
          </Tip>
          {reads && <StatusLine rail={rail} status={sidebarStatus(counts)} />}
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

function NavLink({
  item,
  rail,
  drawer,
  count,
  onNavigate,
}: {
  item: NavItem;
  rail: boolean;
  drawer: boolean;
  count: CountState | undefined;
  onNavigate: () => void;
}) {
  const { t } = useI18n();
  const Icon = icons[item.icon];
  const label = t(item.key);
  const n = count?.n ?? 0;
  const failed = count?.failed ?? false;
  // Until its count answers, a badge says so: the nav agrees with "Checking…" in the status line.
  const loading = count !== undefined && count.n === undefined && !failed;
  const shown = countText(n, item.count === "pending" ? LIST_LIMIT : Number.POSITIVE_INFINITY);
  // A count that could not load shows "?" rather than vanishing, which would read as "none".
  const badge = loading || failed || n > 0;
  const tone =
    loading || failed
      ? "bg-hover text-muted"
      : item.count === "alerts"
        ? "bg-red text-on-red"
        : item.count === "off"
          ? "bg-red-bg text-red"
          : "bg-orange-bg text-orange";
  const badgeText = loading ? "…" : failed ? "?" : item.count === "off" && !rail ? t("ks.offCount", { n: shown }) : shown;
  const detail = loading
    ? t("sidebar.countLoading")
    : failed
      ? t("sidebar.countFailed")
      : n > 0
        ? countDetail(t, item.count, shown)
        : undefined;
  const key = GOTO_KEYS[item.to];
  const hint = key ? t("sidebar.goto", { k: key }) : undefined;
  // The shortcut is the link's description, so it is announced on keyboard focus, not only shown
  // on mouse hover.
  const hintId = useId();
  return (
    <Tip label={label} details={[detail, hint]} show={rail}>
      <Link
        to={item.to}
        activeOptions={{ exact: item.to === "/" }}
        onClick={onNavigate}
        aria-label={rail ? [label, detail].filter(Boolean).join(", ") : undefined}
        title={!rail ? hint : undefined}
        aria-describedby={hint ? hintId : undefined}
        className={cn(
          "relative flex items-center gap-3 rounded-control text-base text-ink-2 hover:bg-hover hover:text-ink",
          "data-[status=active]:bg-active-nav data-[status=active]:font-semibold data-[status=active]:text-ink",
          // The tint alone is 1.1:1; a 3px ink bar marks the current page at well over 3:1.
          "data-[status=active]:before:absolute data-[status=active]:before:inset-y-2 data-[status=active]:before:w-[3px] data-[status=active]:before:rounded-pill data-[status=active]:before:bg-ink data-[status=active]:before:content-['']",
          rail
            ? "size-10 justify-center data-[status=active]:before:left-0"
            : cn("px-2 data-[status=active]:before:left-0", drawer ? "min-h-11" : "h-9 [@media(max-height:620px)]:h-8"),
        )}
      >
        <Icon aria-hidden className="size-[18px] shrink-0" />
        {!rail && <span>{label}</span>}
        {!rail && detail && <span className="sr-only">, {detail}</span>}
        {badge && (
          <span
            aria-hidden
            className={cn(
              "num grid place-items-center rounded-pill font-bold",
              tone,
              rail
                ? "absolute -top-1 -right-1 h-4 min-w-4 px-1 text-2xs"
                : "ml-auto h-5 min-w-5 px-1.5 text-2xs whitespace-nowrap",
            )}
          >
            {badgeText}
          </span>
        )}
        {hint && (
          <span id={hintId} hidden>
            {hint}
          </span>
        )}
      </Link>
    </Tip>
  );
}

function countDetail(t: Translate, kind: NavCount | undefined, n: string): string {
  if (kind === "alerts") return t("sidebar.tip.alerts", { n });
  if (kind === "off") return t("sidebar.tip.off", { n });
  return t("sidebar.tip.pending", { n });
}

// "1 alert open / checked 20 s ago", "All clear", "Checking…" or "Can't check alerts". The "checked"
// age is the oldest of the sidebar's counts; it refreshes every 10 s.
function StatusLine({ rail, status }: { rail: boolean; status: SidebarStatus }) {
  const { t } = useI18n();
  const [now, setNow] = useState(Date.now);
  useEffect(() => {
    const id = setInterval(() => setNow(Date.now()), 10_000);
    return () => clearInterval(id);
  }, []);
  // "checked" only beside a verdict: never next to "Checking…" or "Can't check alerts".
  const at = "at" in status ? status.at : 0;
  const ago = agoParts(now - at);
  const checked = at ? t("sidebar.checked", { ago: t(`time.ago.${ago.unit}`, { n: ago.n }) }) : undefined;
  const tone = status.state === "open" ? "bg-red" : status.state === "clear" ? "bg-green" : "bg-muted";
  const text =
    status.state === "checking"
      ? t("sidebar.checking")
      : status.state === "unknown"
        ? t("sidebar.statusUnknown")
        : status.state === "clear"
          ? t("overview.allClearTitle")
          : status.open === 1
            ? t("sidebar.alertsOpenOne")
            : t("sidebar.alertsOpenMany", { n: status.open });
  return (
    <Tip label={text} details={[checked]} show={rail}>
      <Link
        to="/alerts"
        aria-label={rail ? [text, checked].filter(Boolean).join(". ") : undefined}
        className={cn(
          "flex items-center gap-2 rounded-control border border-line bg-raised text-xs text-ink-2 hover:bg-hover",
          rail ? "size-10 justify-center" : "min-h-9 px-2.5 py-2",
        )}
      >
        <span aria-hidden className={cn("size-2 shrink-0 rounded-pill", tone)} />
        {!rail && (
          // Two lines, so neither phrase is ever broken across them (Lao especially).
          <span className="grid min-w-0">
            <b className="font-semibold text-ink">{text}</b>
            {checked && <span>{checked}</span>}
          </span>
        )}
      </Link>
    </Tip>
  );
}

// A tooltip only in the rail, where names are hidden; elsewhere the child shows its own name.
function Tip({
  label,
  details = [],
  show,
  children,
}: {
  label: string;
  details?: (string | undefined)[];
  show: boolean;
  children: ReactNode;
}) {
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
          {details.filter(Boolean).map((d) => (
            <span key={d} className="font-normal opacity-75">
              {d}
            </span>
          ))}
        </Tooltip.Content>
      </Tooltip.Portal>
    </Tooltip.Root>
  );
}
