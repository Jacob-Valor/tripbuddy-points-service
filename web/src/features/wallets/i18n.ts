import { type I18nKey, useI18n } from "../../lib/i18n";
import en from "./locales/en.json";
import lo from "./locales/lo.json";

// The wallet screens' texts load with their route chunks, out of the first screen (the 150 KB
// budget); the nav label stays in the main dictionaries.
export type WalletKey = keyof typeof en;
export type WalletTranslate = (k: I18nKey | WalletKey, vars?: Record<string, string | number>) => string;
const dicts: Record<"en" | "lo", Record<WalletKey, string>> = { en, lo };

export function useWalletI18n() {
  const base = useI18n();
  const t: WalletTranslate = (k, vars) =>
    k in en
      ? (dicts[base.lang][k as WalletKey] ?? en[k as WalletKey]).replace(/\{(\w+)\}/g, (_, v: string) =>
          String(vars?.[v] ?? `{${v}}`),
        )
      : base.t(k as I18nKey, vars);
  return { ...base, t };
}
