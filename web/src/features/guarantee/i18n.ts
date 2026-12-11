import type { I18nKey } from "../../lib/i18n";
import { useScopedI18n } from "../../lib/i18n-scoped";
import en from "./locales/en.json";
import lo from "./locales/lo.json";

// The guarantee texts (intent 0044 part 2) load with the Guarantee and Founding Creators routes; the
// nav label stays in the main dictionaries.
export type GuaranteeKey = keyof typeof en;
export type GuaranteeTranslate = (k: I18nKey | GuaranteeKey, vars?: Record<string, string | number>) => string;

export function useGuaranteeI18n() {
  return useScopedI18n<GuaranteeKey>({ en, lo });
}
