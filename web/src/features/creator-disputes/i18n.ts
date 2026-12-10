import type { I18nKey } from "../../lib/i18n";
import { useScopedI18n } from "../../lib/i18n-scoped";
import en from "./locales/en.json";
import lo from "./locales/lo.json";

// The creator disputes pages' texts (intent 0045) load with their lazy routes;
// the nav label stays in the main dictionaries.
export type DisputesKey = keyof typeof en;
export type DisputesTranslate = (k: I18nKey | DisputesKey, vars?: Record<string, string | number>) => string;

export function useDisputesI18n() {
  return useScopedI18n<DisputesKey>({ en, lo });
}
