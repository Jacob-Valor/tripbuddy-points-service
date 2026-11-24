import { Outlet } from "@tanstack/react-router";
import { useEffect, useState } from "react";
import { EnvStrip } from "./shell/EnvStrip";
import { SearchPalette } from "./shell/SearchPalette";
import { Sidebar } from "./shell/Sidebar";
import { TopBar } from "./shell/TopBar";

export function AppShell() {
  const [navOpen, setNavOpen] = useState(false);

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

  return (
    <div className="flex min-h-dvh flex-col">
      <EnvStrip />
      <div className="grid flex-1 grid-cols-[248px_minmax(0,1fr)] max-[1099px]:grid-cols-[72px_minmax(0,1fr)] max-[600px]:grid-cols-[minmax(0,1fr)]">
        <Sidebar open={navOpen} onNavigate={() => setNavOpen(false)} />
        {navOpen && (
          <div aria-hidden className="fixed inset-0 z-30 bg-scrim min-[601px]:hidden" onClick={() => setNavOpen(false)} />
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
