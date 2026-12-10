import type { I18nKey } from "../../lib/i18n";
import { useScopedI18n } from "../../lib/i18n-scoped";
import en from "./locales/en.json";
import lo from "./locales/lo.json";

// The creator payout pages' texts (intent 0043) load with their lazy routes; the nav label stays
// in the main dictionaries.
export type PayoutsKey = keyof typeof en;
export type PayoutsTranslate = (k: I18nKey | PayoutsKey, vars?: Record<string, string | number>) => string;

export function usePayoutsI18n() {
  return useScopedI18n<PayoutsKey>({ en, lo });
}
