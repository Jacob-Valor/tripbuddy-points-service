import { can, type Permission, type Session } from "../../features/auth/session";
import type { I18nKey } from "../../lib/i18n";

export type NavIcon = "overview" | "alerts" | "adjustments" | "wallets" | "reports" | "switches";
export type NavCount = "alerts" | "pending" | "off";
export type NavItem = { to: string; key: I18nKey; icon: NavIcon; perm: Permission; count?: NavCount };
export type NavGroup = { key: "monitor" | "points" | "controls"; items: NavItem[] };

// Spec §3: three groups in the order staff check them.
const NAV: NavGroup[] = [
  {
    key: "monitor",
    items: [
      { to: "/", key: "nav.overview", icon: "overview", perm: "bp.read" },
      { to: "/alerts", key: "nav.alerts", icon: "alerts", perm: "bp.read", count: "alerts" },
    ],
  },
  {
    key: "points",
    items: [
      { to: "/adjustments", key: "nav.adjustments", icon: "adjustments", perm: "bp.read", count: "pending" },
      { to: "/wallets", key: "nav.wallets", icon: "wallets", perm: "bp.read" },
      { to: "/reports", key: "nav.reports", icon: "reports", perm: "bp.report" },
    ],
  },
  {
    key: "controls",
    items: [{ to: "/kill-switches", key: "nav.killSwitches", icon: "switches", perm: "bp.read", count: "off" }],
  },
];

export function visibleNav(s: Session | null): NavGroup[] {
  return NAV.map((g) => ({ ...g, items: g.items.filter((i) => can(s, i.perm)) })).filter((g) => g.items.length > 0);
}

// The group a path belongs to (for the breadcrumb); pages outside the nav (profile) have none.
export function groupOf(path: string): NavGroup["key"] | undefined {
  return NAV.find((g) => g.items.some((i) => (i.to === "/" ? path === "/" : path === i.to || path.startsWith(`${i.to}/`))))?.key;
}
