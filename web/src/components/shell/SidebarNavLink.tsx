import { Link } from "@tanstack/react-router";
import {
  ArrowUpDown,
  BadgeCheck,
  Banknote,
  Bell,
  FileSpreadsheet,
  FileText,
  Gift,
  HandCoins,
  Landmark,
  LayoutGrid,
  type LucideIcon,
  Megaphone,
  MessageSquareText,
  NotebookPen,
  Power,
  ShieldAlert,
  ShieldUser,
  Store,
  Ticket,
  Wallet,
} from "lucide-react";
import { useId } from "react";
import { cn } from "../../lib/cn";
import { type Translate, useI18n } from "../../lib/i18n";
import type { NavCount, NavIcon, NavItem } from "./nav";
import { Tip } from "./SidebarTip";
import { type CountState, countText } from "./status";

const icons: Record<NavIcon, LucideIcon> = {
  overview: LayoutGrid,
  alerts: Bell,
  adjustments: ArrowUpDown,
  reviews: MessageSquareText,
  wallets: Wallet,
  reports: FileText,
  switches: Power,
  issues: NotebookPen,
  accounts: Landmark,
  campaigns: Megaphone,
  creators: BadgeCheck,
  statements: FileSpreadsheet,
  users: ShieldUser,
  farming: ShieldAlert,
  vendors: Store,
  vouchers: Ticket,
  rewards: Gift,
  payouts: Banknote,
  guarantee: HandCoins,
};

export function NavLink({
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
  const shown = count ? countText(count) : "0";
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
  const hint = t("sidebar.goto", { k: item.goto.toUpperCase() });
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
