import { createContext, type ReactNode, useContext, useRef, useState } from "react";
import type en from "../locales/en.json";

export type Lang = "lo" | "en";
export type I18nKey = keyof typeof en;
type Key = I18nKey;
export type Dict = Record<Key, string>;

// One dictionary per chunk: main.tsx awaits the saved language before the first render, the other
// loads when staff switch. Both stay out of the first-screen budget. locales.test.ts keeps the keys equal.
const loaders: Record<Lang, () => Promise<{ default: Dict }>> = {
  en: () => import("../locales/en.json"),
  lo: () => import("../locales/lo.json"),
};

export function savedLang(storage: Pick<Storage, "getItem">): Lang {
  return storage.getItem("lang") === "en" ? "en" : "lo";
}

export async function loadDict(l: Lang): Promise<Dict> {
  return (await loaders[l]()).default;
}

export type Translate = (k: Key, vars?: Record<string, string | number>) => string;
type I18n = { lang: Lang; setLang: (l: Lang) => void; t: Translate };
const Ctx = createContext<I18n | null>(null);

export function I18nProvider({ children, ...initial }: { lang: Lang; dict: Dict; children: ReactNode }) {
  const [{ lang, dict }, setActive] = useState(initial);
  // The last language asked for: a slower load of an earlier choice must not win.
  const wanted = useRef(initial.lang);
  const setLang = (l: Lang) => {
    wanted.current = l;
    void loadDict(l).then((d) => {
      if (wanted.current !== l) return;
      localStorage.setItem("lang", l);
      document.documentElement.lang = l;
      setActive({ lang: l, dict: d });
    });
  };
  const t = (k: Key, vars?: Record<string, string | number>) =>
    dict[k].replace(/\{(\w+)\}/g, (_, v: string) => String(vars?.[v] ?? `{${v}}`));
  return <Ctx.Provider value={{ lang, setLang, t }}>{children}</Ctx.Provider>;
}

export function useI18n(): I18n {
  const v = useContext(Ctx);
  if (!v) throw new Error("useI18n outside I18nProvider");
  return v;
}
