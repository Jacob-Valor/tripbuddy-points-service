import { type I18nKey, useI18n } from "../../lib/i18n";
import en from "./locales/en.json";
import lo from "./locales/lo.json";

// The user status screen's texts (intent 0057) load with its lazy routes, out of the first screen;
// the nav label stays in the main dictionaries.
export type UserStatusKey = keyof typeof en;
export type UserStatusTranslate = (k: I18nKey | UserStatusKey, vars?: Record<string, string | number>) => string;
const dicts: Record<"en" | "lo", Record<UserStatusKey, string>> = { en, lo };

export function useUserStatusI18n() {
  const base = useI18n();
  const t: UserStatusTranslate = (k, vars) =>
    k in en
      ? (dicts[base.lang][k as UserStatusKey] ?? en[k as UserStatusKey]).replace(/\{(\w+)\}/g, (_, v: string) =>
          String(vars?.[v] ?? `{${v}}`),
        )
      : base.t(k as I18nKey, vars);
  return { ...base, t };
}
