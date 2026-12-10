import type { I18nKey } from "../../lib/i18n";
import { useScopedI18n } from "../../lib/i18n-scoped";
import en from "./locales/en.json";
import lo from "./locales/lo.json";

// The creator cash pages' texts (intent 0042) load with their lazy routes and the creator page;
// the nav label stays in the main dictionaries.
export type CreatorCashKey = keyof typeof en;
export type CreatorCashTranslate = (k: I18nKey | CreatorCashKey, vars?: Record<string, string | number>) => string;

export function useCreatorCashI18n() {
  return useScopedI18n<CreatorCashKey>({ en, lo });
}
