import type { I18nKey } from "../../lib/i18n";
import { useScopedI18n } from "../../lib/i18n-scoped";
import en from "./locales/en.json";
import lo from "./locales/lo.json";

// The creators pages' texts (intent 0041) load with their lazy routes; the nav label stays in the
// main dictionaries.
export type CreatorsKey = keyof typeof en;
export type CreatorsTranslate = (k: I18nKey | CreatorsKey, vars?: Record<string, string | number>) => string;

export function useCreatorsI18n() {
  return useScopedI18n<CreatorsKey>({ en, lo });
}
