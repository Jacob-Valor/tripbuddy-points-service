import type { I18nKey } from "../../lib/i18n";
import { useScopedI18n } from "../../lib/i18n-scoped";
import en from "./locales/en.json";
import lo from "./locales/lo.json";

// The wallet screens' texts load with their route chunks, out of the first screen (the 150 KB
// budget); the nav label stays in the main dictionaries.
export type WalletKey = keyof typeof en;
export type WalletTranslate = (k: I18nKey | WalletKey, vars?: Record<string, string | number>) => string;

export function useWalletI18n() {
  return useScopedI18n<WalletKey>({ en, lo });
}
