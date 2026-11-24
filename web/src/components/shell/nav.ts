import { can, type Permission, type Session } from "../../features/auth/session";
import type { I18nKey } from "../../lib/i18n";
import type { FileRoutesByTo } from "../../routeTree.gen";

// A page the nav links to: any route of the tree without a parameter, except the sign-in and the
// profile (reached from the account menu). Renaming a route fails to compile here.
export type NavPath = Exclude<keyof FileRoutesByTo, "/login" | "/profile" | `${string}$${string}`>;

export type NavIcon = "overview" | "alerts" | "adjustments" | "wallets" | "reports" | "switches";
export type NavCount = "alerts" | "pending" | "off";
// `goto` is the letter of "G then <letter>" (AppShell); the hint in the sidebar derives from it.
export type NavItem = { to: NavPath; key: I18nKey; icon: NavIcon; perm: Permission; goto: string; count?: NavCount };
export type NavGroup = { key: "monitor" | "points" | "controls"; items: NavItem[] };

// Spec §3: three groups in the order staff check them. The one table of pages: nav, "G then" jumps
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
      { to: "/wallets", key: "nav.wallets", icon: "wallets", perm: "bp.read", goto: "w" },
      { to: "/reports", key: "nav.reports", icon: "reports", perm: "bp.report", goto: "r" },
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
// Whether a path is the page or one of its sub-pages.
export const onPage = (path: string, to: NavPath) => (to === "/" ? path === "/" : path === to || path.startsWith(`${to}/`));

// The group a path belongs to (for the breadcrumb); pages outside the nav (profile) have none.
export function groupOf(path: string): NavGroup["key"] | undefined {
  return NAV.find((g) => g.items.some((i) => onPage(path, i.to)))?.key;
}
