import { Link } from "@tanstack/react-router";
import { ChevronDown, LogOut, User } from "lucide-react";
import { DropdownMenu as M } from "radix-ui";
import type { ReactNode } from "react";
import { useAuth } from "../../features/auth/SessionProvider";
import { type Lang, useI18n } from "../../lib/i18n";
import type { ThemePref } from "../../lib/theme";
import { LANG_OPTIONS, useThemeOptions, useThemePref } from "./Preferences";

const item = "flex h-9 cursor-pointer items-center gap-2 rounded-control px-2 text-base data-highlighted:bg-hover [&_svg]:size-4";

export function AccountMenu() {
  const { session, signOut } = useAuth();
  const { t, lang, setLang } = useI18n();
  const [theme, setTheme] = useThemePref();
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
          <M.Item asChild className={item}>
            <Link to="/profile">
              <User aria-hidden />
              {t("nav.profile")}
            </Link>
          </M.Item>
          <M.Separator className="my-1 h-px bg-line" />
          <MenuSegments<ThemePref> label={t("theme.label")} value={theme} onChange={setTheme} options={useThemeOptions()} />
          <MenuSegments<Lang> label={t("shell.language")} value={lang} onChange={setLang} options={LANG_OPTIONS} />
          <M.Separator className="my-1 h-px bg-line" />
          <M.Item onSelect={signOut} className={item}>
            <LogOut aria-hidden />
            {t("auth.signOut")}
          </M.Item>
        </M.Content>
      </M.Portal>
    </M.Root>
  );
}

// A segmented look built from menu radio items: arrow keys reach every option (plain buttons in a
// Radix menu are skipped by its roving focus), and choosing one keeps the menu open.
function MenuSegments<T extends string>({
  label,
  value,
  onChange,
  options,
}: {
  label: string;
  value: T;
  onChange: (v: T) => void;
  options: { value: T; label: ReactNode }[];
}) {
  return (
    <M.Group className="grid gap-1.5 px-2 py-1.5">
      <M.Label className="text-xs font-semibold text-muted">{label}</M.Label>
      <M.RadioGroup
        value={value}
        onValueChange={(v) => onChange(v as T)}
        className="flex flex-wrap gap-0.5 rounded-control bg-hover p-0.5"
      >
        {options.map((o) => (
          <M.RadioItem
            key={o.value}
            value={o.value}
            onSelect={(e) => e.preventDefault()}
            className="inline-flex h-7 cursor-pointer items-center gap-1.5 rounded-nested px-3 text-sm text-ink-2 outline-offset-0 data-highlighted:text-ink data-highlighted:outline-2 data-highlighted:outline-accent data-[state=checked]:bg-surface data-[state=checked]:font-semibold data-[state=checked]:text-ink data-[state=checked]:shadow-card [&_svg]:size-3.5"
          >
            {o.label}
          </M.RadioItem>
        ))}
      </M.RadioGroup>
    </M.Group>
  );
}
