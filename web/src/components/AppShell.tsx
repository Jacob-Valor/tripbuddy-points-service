import { Outlet, useNavigate } from "@tanstack/react-router";
import { type CSSProperties, useEffect, useRef, useState } from "react";
import { useAuth } from "../features/auth/SessionProvider";
import { cn } from "../lib/cn";
import { config } from "../lib/config";
import { EnvStrip } from "./shell/EnvStrip";
import { type GotoState, nextGoto } from "./shell/goto";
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

  // Phone drawer (spec §3): Esc closes it; opening moves focus to the first link.
  useEffect(() => {
    if (!navOpen) return;
    document.querySelector<HTMLElement>("#sidebar nav a")?.focus();
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== "Escape") return;
      setNavOpen(false);
      document.querySelector<HTMLElement>('[aria-controls="sidebar"]')?.focus();
    };
    addEventListener("keydown", onKey);
    return () => removeEventListener("keydown", onKey);
  }, [navOpen]);

  // "G then O/A/W/K/R" page jumps: never while typing, with modifiers, or over a dialog; only to
  // pages this session can see.
  useEffect(() => {
    const allowed = new Set(visibleNav(session).flatMap((g) => g.items.map((i) => i.to)));
    const onKey = (e: KeyboardEvent) => {
      const typing = e.target instanceof HTMLElement && e.target.closest("input, textarea, select, [contenteditable]");
      if (typing || e.metaKey || e.ctrlKey || e.altKey || document.querySelector('[role="dialog"], [role="menu"]')) return;
      const next = nextGoto(goto.current, e.key, Date.now());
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
          onNavigate={() => setNavOpen(false)}
          canCollapse={sidebar.canCollapse}
          collapsed={sidebar.collapsed}
          onToggleCollapse={sidebar.toggle}
        />
        {navOpen && sidebar.mode === "drawer" && (
          <div aria-hidden className="fixed inset-0 z-30 bg-scrim" onClick={() => setNavOpen(false)} />
        )}
        <div className="flex min-w-0 flex-col">
          <TopBar navOpen={navOpen} onMenu={() => setNavOpen((o) => !o)} search={<SearchPalette />} />
          <main className="mx-auto grid w-full max-w-[1200px] content-start gap-6 px-8 pt-8 pb-16 max-[820px]:px-4 max-[820px]:pt-6">
            <Outlet />
          </main>
        </div>
      </div>
    </div>
  );
}
