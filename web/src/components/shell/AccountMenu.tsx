import { ChevronDown, LogOut, Monitor, Moon, Sun } from "lucide-react";
import { DropdownMenu as M } from "radix-ui";
import { useState } from "react";
import { useAuth } from "../../features/auth/SessionProvider";
import { type Lang, useI18n } from "../../lib/i18n";
import { applyThemePref, readThemePref, type ThemePref } from "../../lib/theme";
import { Segmented } from "../ui/segmented";

export function AccountMenu() {
  const { session, signOut } = useAuth();
  const { t, lang, setLang } = useI18n();
  const [theme, setTheme] = useState<ThemePref>(() => readThemePref(localStorage));
  const who = session?.subject ?? "";
  return (
    <M.Root>
      <M.Trigger
        aria-label={t("shell.account")}
        className="flex h-9 items-center gap-2 rounded-pill py-1 pr-2 pl-1 text-sm font-semibold hover:bg-hover"
      >
        <span aria-hidden className="grid size-7 place-items-center rounded-pill border border-line bg-raised text-xs">
          {who.slice(0, 1).toUpperCase()}
        </span>
        <span className="max-w-32 truncate max-[820px]:sr-only">{who}</span>
        <ChevronDown aria-hidden className="size-4 text-muted" />
      </M.Trigger>
      <M.Portal>
        <M.Content
          align="end"
          sideOffset={6}
          className="z-50 grid w-80 max-w-[calc(100vw-1rem)] gap-1 rounded-card border border-line bg-surface p-2 shadow-pop"
        >
          <div className="grid px-2 py-1.5">
            <b className="truncate text-base">{who}</b>
            <small className="text-xs text-muted">{t("app.console")}</small>
          </div>
          <M.Separator className="my-1 h-px bg-line" />
          {/* Segmented controls keep the menu open; Radix item semantics are for one-shot actions. */}
          <div className="grid gap-1.5 px-2 py-1.5">
            <span className="text-xs font-semibold text-muted">{t("theme.label")}</span>
            <Segmented<ThemePref>
              label={t("theme.label")}
              value={theme}
              onChange={(p) => {
                applyThemePref(p, document.documentElement, localStorage);
                setTheme(p);
              }}
              options={[
                { value: "system", label: [<Monitor key="i" aria-hidden />, t("theme.system")] },
                { value: "light", label: [<Sun key="i" aria-hidden />, t("theme.light")] },
                { value: "dark", label: [<Moon key="i" aria-hidden />, t("theme.dark")] },
              ]}
            />
          </div>
          <div className="grid gap-1.5 px-2 py-1.5">
            <span className="text-xs font-semibold text-muted">{t("shell.language")}</span>
            <Segmented<Lang>
              label={t("shell.language")}
              value={lang}
              onChange={setLang}
              options={[
                { value: "lo", label: "ລາວ" },
                { value: "en", label: "English" },
              ]}
            />
          </div>
          <M.Separator className="my-1 h-px bg-line" />
          <M.Item
            onSelect={signOut}
            className="flex h-9 cursor-pointer items-center gap-2 rounded-control px-2 text-base outline-none data-highlighted:bg-hover"
          >
            <LogOut aria-hidden className="size-4" />
            {t("auth.signOut")}
          </M.Item>
        </M.Content>
      </M.Portal>
    </M.Root>
  );
}
