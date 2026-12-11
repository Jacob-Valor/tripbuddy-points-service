import { can, type Permission, type Session } from "../../features/auth/session";
import type { I18nKey } from "../../lib/i18n";
import type { FileRoutesByTo } from "../../routeTree.gen";

// A page the nav links to: any route of the tree without a parameter, except the sign-in and the
// profile (reached from the account menu). Renaming a route fails to compile here.
export type NavPath = Exclude<keyof FileRoutesByTo, "/login" | "/profile" | `${string}$${string}`>;

export type NavIcon =
  | "overview"
  | "alerts"
  | "adjustments"
  | "reviews"
  | "wallets"
  | "reports"
  | "switches"
  | "issues"
  | "accounts"
  | "campaigns"
  | "creators"
  | "statements"
  | "users"
  | "farming"
  | "vendors"
  | "vouchers"
  | "rewards"
  | "payouts"
  | "guarantee";
export type NavCount = "alerts" | "pending" | "off" | "issues";
// `goto` is the letter of "G then <letter>" (AppShell); the hint in the sidebar derives from it.
export type NavItem = { to: NavPath; key: I18nKey; icon: NavIcon; perm: Permission; goto: string; count?: NavCount };
export type NavGroup = { key: "monitor" | "points" | "funds" | "controls"; items: NavItem[] };

// Spec §3 (and intent 0038: Funds, option C's accounts and sponsors, after Points): four groups in the order staff check them. The one table of pages: nav, "G then" jumps
// and the search palette's pages all read it.
const NAV: NavGroup[] = [
  {
    key: "monitor",
    items: [
      { to: "/", key: "nav.overview", icon: "overview", perm: "bp.read", goto: "o" },
      { to: "/alerts", key: "nav.alerts", icon: "alerts", perm: "bp.read", goto: "l", count: "alerts" },
    ],
  },
  {
    key: "points",
    items: [
      { to: "/adjustments", key: "nav.adjustments", icon: "adjustments", perm: "bp.read", goto: "a", count: "pending" },
      { to: "/reviews", key: "nav.reviews", icon: "reviews", perm: "bp.read", goto: "v" },
      { to: "/wallets", key: "nav.wallets", icon: "wallets", perm: "bp.read", goto: "w" },
      { to: "/creators", key: "nav.creators", icon: "creators", perm: "bp.read", goto: "e" },
      { to: "/founding-creators", key: "nav.foundingCreators", icon: "creators", perm: "bp.read", goto: "n" },
      { to: "/guarantee", key: "nav.guarantee", icon: "guarantee", perm: "bp.read", goto: "t" },
      { to: "/users", key: "nav.userStatus", icon: "users", perm: "bp.read", goto: "u" },
      { to: "/vouchers", key: "nav.vouchers", icon: "vouchers", perm: "bp.read", goto: "h" },
      { to: "/rewards", key: "nav.rewards", icon: "rewards", perm: "bp.read", goto: "d" },
      { to: "/reports", key: "nav.reports", icon: "reports", perm: "bp.report", goto: "r" },
      { to: "/farming", key: "nav.farming", icon: "farming", perm: "bp.report", goto: "f" },
    ],
  },
  {
    key: "funds",
    items: [
      { to: "/issues", key: "nav.issues", icon: "issues", perm: "bp.read", goto: "i", count: "issues" },
      { to: "/accounts", key: "nav.accounts", icon: "accounts", perm: "bp.read", goto: "b" },
      { to: "/campaigns", key: "nav.campaigns", icon: "campaigns", perm: "bp.read", goto: "c" },
      { to: "/statements", key: "nav.statements", icon: "statements", perm: "bp.report", goto: "s" },
      { to: "/vendors", key: "nav.vendors", icon: "vendors", perm: "bp.read", goto: "p" },
      { to: "/payouts", key: "nav.payouts", icon: "payouts", perm: "bp.payout", goto: "y" },
    ],
  },
  {
    key: "controls",
    items: [{ to: "/kill-switches", key: "nav.killSwitches", icon: "switches", perm: "bp.read", goto: "k", count: "off" }],
  },
];

export const NAV_ITEMS: readonly NavItem[] = NAV.flatMap((g) => g.items);

export function visibleNav(s: Session | null): NavGroup[] {
  return NAV.map((g) => ({ ...g, items: g.items.filter((i) => can(s, i.perm)) })).filter((g) => g.items.length > 0);
}
export const onPage = (path: string, to: NavPath) => (to === "/" ? path === "/" : path === to || path.startsWith(`${to}/`));

// The group a path belongs to (for the breadcrumb); pages outside the nav (profile) have none.
export function groupOf(path: string): NavGroup["key"] | undefined {
  return NAV.find((g) => g.items.some((i) => onPage(path, i.to)))?.key;
}
