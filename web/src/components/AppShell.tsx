import { Outlet, useNavigate } from "@tanstack/react-router";
import { type CSSProperties, useEffect, useRef, useState } from "react";
import { useAuth } from "../features/auth/SessionProvider";
import { cn } from "../lib/cn";
import { config } from "../lib/config";
import { useI18n } from "../lib/i18n";
import { EnvStrip } from "./shell/EnvStrip";
import { type GotoState, gotoKey, nextGoto } from "./shell/goto";
import { visibleNav } from "./shell/nav";
import { SearchPalette } from "./shell/SearchPalette";
import { Sidebar } from "./shell/Sidebar";
import { TopBar } from "./shell/TopBar";
import { useSidebarMode } from "./shell/useSidebarMode";

export function AppShell() {
  const [navOpen, setNavOpen] = useState(false);
  const sidebar = useSidebarMode();
  const navigate = useNavigate();
  const { session } = useAuth();
  const goto = useRef<GotoState>({ armedAt: null });
  const { t } = useI18n();
  const drawerOpen = navOpen && sidebar.mode === "drawer";

  // Every way out of the drawer puts focus somewhere useful: back on the menu button (Esc, the
  // scrim), or on the page when a link was followed.
  const closeDrawer = (to: "menu" | "page") => {
    setNavOpen(false);
    focusAfterClose(to);
  };

  // Phone drawer (spec §3) is modal: focus starts on the first link, Tab wraps inside it, the page
  // behind is inert (see below) and does not scroll, and Esc closes it.
  useEffect(() => {
    if (!drawerOpen) return;
    // After the drawer is visible: focusing it in the same frame it stops being hidden does nothing.
    requestAnimationFrame(() => requestAnimationFrame(() => document.querySelector<HTMLElement>("#sidebar nav a")?.focus()));
    const html = document.documentElement;
    const overflow = html.style.overflow;
    html.style.overflow = "hidden";
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        setNavOpen(false);
        focusAfterClose("menu");
      }
      if (e.key !== "Tab") return;
      const stops = [...document.querySelectorAll<HTMLElement>("#sidebar a[href], #sidebar button:not([disabled])")];
      const first = stops[0];
      const last = stops.at(-1);
      const inside = document.activeElement instanceof HTMLElement && document.activeElement.closest("#sidebar");
      if (!inside || (e.shiftKey ? document.activeElement === first : document.activeElement === last)) {
        e.preventDefault();
        (e.shiftKey ? last : first)?.focus();
      }
    };
    addEventListener("keydown", onKey);
    return () => {
      html.style.overflow = overflow;
      removeEventListener("keydown", onKey);
    };
  }, [drawerOpen]);

  // Widening the window past phone size closes the drawer, so it never comes back open.
  useEffect(() => {
    if (sidebar.mode !== "drawer") setNavOpen(false);
  }, [sidebar.mode]);

  // "G then O/L/A/W/K/R" page jumps: never while typing, with modifiers, or over a dialog; only to
  // pages this session can see. Keys come from the physical key, so a Lao layout works too.
  useEffect(() => {
    const allowed = new Set(visibleNav(session).flatMap((g) => g.items.map((i) => i.to)));
    const onKey = (e: KeyboardEvent) => {
      const typing = e.target instanceof HTMLElement && e.target.closest("input, textarea, select, [contenteditable]");
      if (typing || e.metaKey || e.ctrlKey || e.altKey || document.querySelector('[role="dialog"], [role="menu"]')) return;
      const next = nextGoto(goto.current, gotoKey(e), Date.now());
      goto.current = { armedAt: next.armedAt };
      if (next.to && allowed.has(next.to)) navigate({ to: next.to });
    };
    addEventListener("keydown", onKey);
    return () => removeEventListener("keydown", onKey);
  }, [session, navigate]);

  return (
    // --env-h: the environment strip's height, so the pinned sidebar and top bar sit under it.
    <div
      className="flex min-h-dvh flex-col"
      style={{ "--env-h": config().environment === "prod" ? "0px" : "28px" } as CSSProperties}
    >
      <a
        href="#main"
        inert={drawerOpen}
        className="sr-only z-50 rounded-control bg-surface px-3 py-2 font-semibold shadow-pop focus:not-sr-only focus:fixed focus:top-2 focus:left-2"
      >
        {t("shell.skip")}
      </a>
      <EnvStrip />
      <div
        className={cn(
          "grid flex-1",
          sidebar.mode === "full" && "grid-cols-[248px_minmax(0,1fr)]",
          sidebar.mode === "rail" && "grid-cols-[72px_minmax(0,1fr)]",
          sidebar.mode === "drawer" && "grid-cols-[minmax(0,1fr)]",
        )}
      >
        <Sidebar
          mode={sidebar.mode}
          open={navOpen}
          onNavigate={() => drawerOpen && closeDrawer("page")}
          canCollapse={sidebar.canCollapse}
          collapsed={sidebar.collapsed}
          onToggleCollapse={sidebar.toggle}
        />
        {drawerOpen && <div aria-hidden className="fixed inset-0 z-30 bg-scrim" onClick={() => closeDrawer("menu")} />}
        <div className="flex min-w-0 flex-col" inert={drawerOpen}>
          <TopBar navOpen={navOpen} onMenu={() => setNavOpen((o) => !o)} search={<SearchPalette />} />
          <main
            id="main"
            tabIndex={-1}
            className="mx-auto grid w-full max-w-[1200px] content-start gap-6 px-8 pt-8 pb-16 max-[820px]:px-4 max-[820px]:pt-6"
          >
            <Outlet />
          </main>
        </div>
      </div>
    </div>
  );
}

function focusAfterClose(to: "menu" | "page") {
  requestAnimationFrame(() =>
    document.querySelector<HTMLElement>(to === "menu" ? '[aria-controls="sidebar"]' : "#main")?.focus(),
  );
}
