import { createContext, type ReactNode, useContext, useState } from "react";
import en from "../locales/en.json";
import lo from "../locales/lo.json";

export type Lang = "lo" | "en";
export type I18nKey = keyof typeof en;
type Key = I18nKey;
const dicts: Record<Lang, Record<Key, string>> = { en, lo };

export type Translate = (k: Key, vars?: Record<string, string | number>) => string;
type I18n = { lang: Lang; setLang: (l: Lang) => void; t: Translate };
const Ctx = createContext<I18n | null>(null);

export function I18nProvider({ children }: { children: ReactNode }) {
  const [lang, setLangState] = useState<Lang>(() => (localStorage.getItem("lang") === "en" ? "en" : "lo"));
  const setLang = (l: Lang) => {
    localStorage.setItem("lang", l);
    document.documentElement.lang = l;
    setLangState(l);
  };
  const t = (k: Key, vars?: Record<string, string | number>) =>
    (dicts[lang][k] ?? en[k]).replace(/\{(\w+)\}/g, (_, v: string) => String(vars?.[v] ?? `{${v}}`));
  return <Ctx.Provider value={{ lang, setLang, t }}>{children}</Ctx.Provider>;
}

export function useI18n(): I18n {
  const v = useContext(Ctx);
  if (!v) throw new Error("useI18n outside I18nProvider");
  return v;
}
