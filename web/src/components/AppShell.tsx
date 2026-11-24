import { Link, Outlet } from "@tanstack/react-router";
import { useState } from "react";
import { useAuth } from "../features/auth/SessionProvider";
import { can, type Permission } from "../features/auth/session";
import { config } from "../lib/config";
import { type Lang, useI18n } from "../lib/i18n";
import { applyThemePref, readThemePref, type ThemePref } from "../lib/theme";
import { Badge } from "./ui/badge";
import { Button } from "./ui/button";

const links: { to: string; key: Parameters<ReturnType<typeof useI18n>["t"]>[0]; perm: Permission }[] = [
  { to: "/", key: "nav.overview", perm: "bp.read" },
  { to: "/adjustments", key: "nav.adjustments", perm: "bp.read" },
  { to: "/wallets", key: "nav.wallets", perm: "bp.read" },
  { to: "/kill-switches", key: "nav.killSwitches", perm: "bp.read" },
  { to: "/alerts", key: "nav.alerts", perm: "bp.read" },
  { to: "/reports", key: "nav.reports", perm: "bp.report" },
];

export function AppShell() {
  const { session, signOut } = useAuth();
  const { t, lang, setLang } = useI18n();
  const [theme, setTheme] = useState<ThemePref>(() => readThemePref(localStorage));
  const env = config().environment;
  return (
    <div className="min-h-dvh md:grid md:grid-cols-[14rem_1fr]">
      <aside className="border-line border-b p-4 md:border-r md:border-b-0">
        <div className="mb-4 flex items-center gap-2 font-semibold">
          <span className="inline-block size-3 rounded-full bg-accent" />
          Buddy Point
          {env !== "prod" && <Badge tone="warn">{env}</Badge>}
        </div>
        <nav className="flex flex-wrap gap-1 md:grid">
          {links
            .filter((l) => can(session, l.perm))
            .map((l) => (
              <Link
                key={l.to}
                to={l.to}
                activeOptions={{ exact: l.to === "/" }}
                className="rounded-md px-2 py-1 text-sm hover:bg-line/50 data-[status=active]:bg-accent/40 data-[status=active]:font-medium"
              >
                {t(l.key)}
              </Link>
            ))}
        </nav>
        <div className="mt-6 grid gap-2 text-xs text-muted">
          <span>{session?.subject}</span>
          <div className="flex gap-1">
            {(["lo", "en"] as Lang[]).map((l) => (
              <Button key={l} variant={lang === l ? "accent" : "ghost"} onClick={() => setLang(l)}>
                {l === "lo" ? "ລາວ" : "EN"}
              </Button>
            ))}
          </div>
          <fieldset className="flex gap-1">
            <legend className="sr-only">{t("theme.label")}</legend>
            {(["system", "light", "dark"] as ThemePref[]).map((p) => (
              <Button
                key={p}
                variant={theme === p ? "accent" : "ghost"}
                aria-pressed={theme === p}
                onClick={() => {
                  applyThemePref(p, document.documentElement, localStorage);
                  setTheme(p);
                }}
              >
                {t(`theme.${p}`)}
              </Button>
            ))}
          </fieldset>
          <Button variant="outline" onClick={signOut}>
            {t("auth.signOut")}
          </Button>
        </div>
      </aside>
      <main className="p-4 md:p-6">
        <Outlet />
      </main>
    </div>
  );
}
