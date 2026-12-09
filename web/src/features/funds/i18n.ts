import type { I18nKey } from "../../lib/i18n";
import { useScopedI18n } from "../../lib/i18n-scoped";
import en from "./locales/en.json";
import lo from "./locales/lo.json";

// The Funds pages' texts (intent 0038) live here, loaded with their lazy routes, so they stay out of
// the first screen; the nav labels stay in the main dictionaries.
export type FundsKey = keyof typeof en;
export type FundsTranslate = (k: I18nKey | FundsKey, vars?: Record<string, string | number>) => string;

export function useFundsI18n() {
  return useScopedI18n<FundsKey>({ en, lo });
}
