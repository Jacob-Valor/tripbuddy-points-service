import { type I18nKey, useI18n } from "../../lib/i18n";
import en from "./locales/en.json";
import lo from "./locales/lo.json";

// The voucher pages' texts (intent 0045) live here, loaded with their lazy routes, so they stay out
// of the first screen; the nav labels stay in the main dictionaries.
export type VoucherKey = keyof typeof en;
export type VoucherTranslate = (k: I18nKey | VoucherKey, vars?: Record<string, string | number>) => string;
const dicts: Record<"en" | "lo", Record<VoucherKey, string>> = { en, lo };

export function useVoucherI18n() {
  const base = useI18n();
  const t: VoucherTranslate = (k, vars) =>
    k in en
      ? (dicts[base.lang][k as VoucherKey] ?? en[k as VoucherKey]).replace(/\{(\w+)\}/g, (_, v: string) =>
          String(vars?.[v] ?? `{${v}}`),
        )
      : base.t(k as I18nKey, vars);
  return { ...base, t };
}
