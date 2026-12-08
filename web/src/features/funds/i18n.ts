import { type I18nKey, useI18n } from "../../lib/i18n";
import en from "./locales/en.json";
import lo from "./locales/lo.json";

// The Funds pages' texts (intent 0038) live here, loaded with their lazy routes, so they stay out of
// the first screen; the nav labels stay in the main dictionaries.
export type FundsKey = keyof typeof en;
export type FundsTranslate = (k: I18nKey | FundsKey, vars?: Record<string, string | number>) => string;
const dicts: Record<"en" | "lo", Record<FundsKey, string>> = { en, lo };

export function useFundsI18n() {
  const base = useI18n();
  const t: FundsTranslate = (k, vars) =>
    k in en
      ? (dicts[base.lang][k as FundsKey] ?? en[k as FundsKey]).replace(/\{(\w+)\}/g, (_, v: string) =>
          String(vars?.[v] ?? `{${v}}`),
        )
      : base.t(k as I18nKey, vars);
  return { ...base, t };
}
