import { createContext, type ReactNode, useContext, useEffect, useState } from "react";
import lo from "../locales/lo.json";

export type Lang = "lo" | "en";
// Both files have the same keys (locales.test.ts), so Lao, the default, gives the key type.
export type I18nKey = keyof typeof lo;
type Key = I18nKey;
type Dict = Record<Key, string>;

// English loads on demand: Lao is the default, and the first screen stays inside its budget
// (AdminDashboard §4.5). Until English arrives the Lao text shows.
let english: Promise<Dict> | undefined;
const loadEnglish = (): Promise<Dict> => {
  english ??= import("../locales/en.json").then((m) => m.default);
  return english;
};

export type Translate = (k: Key, vars?: Record<string, string | number>) => string;
type I18n = { lang: Lang; setLang: (l: Lang) => void; t: Translate };
const Ctx = createContext<I18n | null>(null);

export function I18nProvider({ children }: { children: ReactNode }) {
  const [lang, setLangState] = useState<Lang>(() => (localStorage.getItem("lang") === "en" ? "en" : "lo"));
  const [en, setEn] = useState<Dict | undefined>();
  useEffect(() => {
    if (lang === "en" && !en) void loadEnglish().then(setEn);
  }, [lang, en]);
  const setLang = (l: Lang) => {
    localStorage.setItem("lang", l);
    document.documentElement.lang = l;
    setLangState(l);
  };
  const dict: Dict = lang === "en" && en ? en : lo;
  const t = (k: Key, vars?: Record<string, string | number>) =>
    (dict[k] ?? lo[k]).replace(/\{(\w+)\}/g, (_, v: string) => String(vars?.[v] ?? `{${v}}`));
  return <Ctx.Provider value={{ lang, setLang, t }}>{children}</Ctx.Provider>;
}

export function useI18n(): I18n {
  const v = useContext(Ctx);
  if (!v) throw new Error("useI18n outside I18nProvider");
  return v;
}
