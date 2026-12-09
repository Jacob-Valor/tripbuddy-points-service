import { type I18nKey, useI18n } from "../../lib/i18n";
import en from "./locales/en.json";
import lo from "./locales/lo.json";

// The Reviews page's texts (intent 0050) live here, loaded with its lazy route, so they stay out of
// the first screen; the nav label stays in the main dictionaries (as features/funds/i18n.ts).
export type ReviewsKey = keyof typeof en;
export type ReviewsTranslate = (k: I18nKey | ReviewsKey, vars?: Record<string, string | number>) => string;
const dicts: Record<"en" | "lo", Record<ReviewsKey, string>> = { en, lo };

export function useReviewsI18n() {
  const base = useI18n();
  const t: ReviewsTranslate = (k, vars) =>
    k in en
      ? (dicts[base.lang][k as ReviewsKey] ?? en[k as ReviewsKey]).replace(/\{(\w+)\}/g, (_, v: string) =>
          String(vars?.[v] ?? `{${v}}`),
        )
      : base.t(k as I18nKey, vars);
  return { ...base, t };
}
