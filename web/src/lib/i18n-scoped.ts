import { type I18nKey, type Lang, useI18n } from "./i18n";

// Texts that load with a lazy chunk (Funds pages, staff enrolment), so they stay out of the first
// screen; any other key falls through to the main dictionaries.
export function useScopedI18n<K extends string>(dicts: Record<Lang, Record<K, string>>) {
  const base = useI18n();
  const t = (k: I18nKey | K, vars?: Record<string, string | number>): string =>
    k in dicts.en
      ? (dicts[base.lang][k as K] ?? dicts.en[k as K]).replace(/\{(\w+)\}/g, (_, v: string) => String(vars?.[v] ?? `{${v}}`))
      : base.t(k as I18nKey, vars);
  return { ...base, t };
}
