import { Link, useRouterState } from "@tanstack/react-router";
import { Bell, ChevronRight, Menu } from "lucide-react";
import type { ReactNode } from "react";
import { useOpenAlerts } from "../../features/alerts/api";
import { useAuth } from "../../features/auth/SessionProvider";
import { can } from "../../features/auth/session";
import { useI18n } from "../../lib/i18n";
import { AccountMenu } from "./AccountMenu";
import { groupOf, visibleNav } from "./nav";

export function TopBar({ navOpen, onMenu, search }: { navOpen: boolean; onMenu: () => void; search?: ReactNode }) {
  const { t } = useI18n();
  const { session } = useAuth();
  const path = useRouterState({ select: (s) => s.location.pathname });
  const reads = can(session, "bp.read");
  const alerts = useOpenAlerts({ enabled: reads });
  const open = alerts.data?.length ?? 0;
  const group = groupOf(path);
  const page = visibleNav(session)
    .flatMap((g) => g.items)
    .find((i) => (i.to === "/" ? path === "/" : path === i.to || path.startsWith(`${i.to}/`)));
  return (
    <header className="sticky top-(--env-h) z-30 flex h-14 items-center gap-3 border-b border-line bg-bg px-6 max-[600px]:px-3">
      <button
        type="button"
        onClick={onMenu}
        aria-label={t("shell.menu")}
        aria-controls="sidebar"
        aria-expanded={navOpen}
        className="hidden size-9 place-items-center rounded-control hover:bg-hover max-[600px]:grid [&_svg]:size-5"
      >
        <Menu aria-hidden />
      </button>
      <nav aria-label={t("shell.breadcrumb")} className="flex min-w-0 flex-1 items-center gap-1.5 text-sm">
        {group && (
          <>
            <span className="text-muted max-[600px]:hidden">{t(`nav.group.${group}`)}</span>
            <ChevronRight aria-hidden className="size-3.5 text-muted max-[600px]:hidden" />
          </>
        )}
        <b aria-current="page" className="truncate font-semibold">
          {page ? t(page.key) : path === "/profile" ? t("nav.profile") : null}
        </b>
      </nav>
      {search}
      {reads && (
        <Link
          to="/alerts"
          aria-label={t("shell.alertsOpen", { n: open })}
          className="relative grid size-9 place-items-center rounded-control text-ink-2 hover:bg-hover hover:text-ink [&_svg]:size-5"
        >
          <Bell aria-hidden />
          {open > 0 && (
            <span className="num absolute -top-0.5 -right-0.5 grid h-4 min-w-4 place-items-center rounded-pill bg-red px-1 text-2xs font-bold text-on-red">
              {open}
            </span>
          )}
        </Link>
      )}
      <AccountMenu />
    </header>
  );
}
