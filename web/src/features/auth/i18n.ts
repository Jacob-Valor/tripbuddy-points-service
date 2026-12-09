import type { I18nKey } from "../../lib/i18n";
import { useScopedI18n } from "../../lib/i18n-scoped";
import en from "./locales/en.json";
import lo from "./locales/lo.json";

// The sign-in, enrolment and step-up texts load with those screens (the lazy /login and staff
// layout chunks), so they stay out of the first screen.
export type AuthKey = keyof typeof en;
export type AuthTranslate = (k: I18nKey | AuthKey, vars?: Record<string, string | number>) => string;

export function useAuthI18n() {
  return useScopedI18n<AuthKey>({ en, lo });
}
