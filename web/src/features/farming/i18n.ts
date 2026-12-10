import { type I18nKey, useI18n } from "../../lib/i18n";
import en from "./locales/en.json";
import lo from "./locales/lo.json";

// The farming report's texts (intent 0055) load with its lazy route; the nav label stays in the main
// dictionaries.
export type FarmingKey = keyof typeof en;
export type FarmingTranslate = (k: I18nKey | FarmingKey, vars?: Record<string, string | number>) => string;
const dicts: Record<"en" | "lo", Record<FarmingKey, string>> = { en, lo };

export function useFarmingI18n() {
  const base = useI18n();
  const t: FarmingTranslate = (k, vars) =>
    k in en
      ? (dicts[base.lang][k as FarmingKey] ?? en[k as FarmingKey]).replace(/\{(\w+)\}/g, (_, v: string) =>
          String(vars?.[v] ?? `{${v}}`),
        )
      : base.t(k as I18nKey, vars);
  return { ...base, t };
}
