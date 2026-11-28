import { Monitor, Moon, Sun } from "lucide-react";
import { type ReactNode, useState } from "react";
import { type Lang, useI18n } from "../../lib/i18n";
import { applyThemePref, readThemePref, type ThemePref } from "../../lib/theme";
import { Segmented } from "../ui/segmented";

export function useThemePref(): [ThemePref, (p: ThemePref) => void] {
  const [theme, setTheme] = useState<ThemePref>(() => readThemePref(localStorage));
  return [
    theme,
    (p) => {
      applyThemePref(p, document.documentElement, localStorage);
      setTheme(p);
    },
  ];
}

export function useThemeOptions(): { value: ThemePref; label: ReactNode }[] {
  const { t } = useI18n();
  return [
    { value: "system", label: [<Monitor key="i" aria-hidden />, t("theme.system")] },
    { value: "light", label: [<Sun key="i" aria-hidden />, t("theme.light")] },
    { value: "dark", label: [<Moon key="i" aria-hidden />, t("theme.dark")] },
  ];
}

export const LANG_OPTIONS: { value: Lang; label: string }[] = [
  { value: "lo", label: "ລາວ" },
  { value: "en", label: "English" },
];

// Theme and language on the profile page (the account menu uses menu radio items instead, so the
// arrow keys reach them).
export function ThemeChoice() {
  const { t } = useI18n();
  const [theme, setTheme] = useThemePref();
  return <Segmented<ThemePref> label={t("theme.label")} value={theme} onChange={setTheme} options={useThemeOptions()} />;
}

export function LangChoice() {
  const { t, lang, setLang } = useI18n();
  return <Segmented<Lang> label={t("shell.language")} value={lang} onChange={setLang} options={LANG_OPTIONS} />;
}
