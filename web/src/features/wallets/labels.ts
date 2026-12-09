import { entryCategoryValues } from "../../lib/api/generated/admin";
import type { EntryCategory, EntryType } from "./api";
import type { WalletTranslate as Translate } from "./i18n";

// Staff-facing words for ledger types and categories (the contract's enums), so no engine string
// ("earn · play") reaches the page, in English or Lao. Both lists come from the generated types, so
// a value the contract adds is a compile error in the locale keys until it has words.
const SOURCES = [...entryCategoryValues, "other"] as const;

const isSource = (v: string): v is (typeof SOURCES)[number] => (SOURCES as readonly string[]).includes(v);

export function typeLabel(t: Translate, type: EntryType): string {
  return t(`wallet.ty.${type}`);
}

// A row's title: the staff reason, else where an earning came from ("Games"), else its type.
export function entryTitle(t: Translate, e: { type: EntryType; category?: EntryCategory; reason?: string }): string {
  if (e.reason) return e.reason;
  if (e.type === "earn" && e.category) return sourceLabel(t, e.category);
  return typeLabel(t, e.type);
}

// A slice of "Where points came from": a category, staff adjustments, or Other.
export function sourceLabel(t: Translate, key: string): string {
  return isSource(key) ? t(`wallet.src.${key}`) : key;
}
