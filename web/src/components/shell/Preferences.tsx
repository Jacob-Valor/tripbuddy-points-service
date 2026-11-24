import { Monitor, Moon, Sun } from "lucide-react";
import { useState } from "react";
import { type Lang, useI18n } from "../../lib/i18n";
import { applyThemePref, readThemePref, type ThemePref } from "../../lib/theme";
import { Segmented } from "../ui/segmented";

// Theme and language, shown in the account menu and on the profile page.
export function ThemeChoice() {
  const { t } = useI18n();
  const [theme, setTheme] = useState<ThemePref>(() => readThemePref(localStorage));
  return (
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
  );
}

export function LangChoice() {
  const { t, lang, setLang } = useI18n();
  return (
    <Segmented<Lang>
      label={t("shell.language")}
      value={lang}
      onChange={setLang}
      options={[
        { value: "lo", label: "ລາວ" },
        { value: "en", label: "English" },
      ]}
    />
  );
}
