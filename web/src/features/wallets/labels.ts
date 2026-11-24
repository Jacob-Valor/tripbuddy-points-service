import type { Translate } from "../../lib/i18n";

// Staff-facing words for ledger types and categories (db/migrations/00001_ledger.sql CHECKs), so
// no engine string ("earn · play") reaches the page, in English or Lao.
const TYPES = ["earn", "spend", "refund", "admin", "expiry", "take_back"] as const;
const SOURCES = ["daily", "create", "visit", "play", "admin", "other"] as const;

const is = <T extends string>(list: readonly T[], v: string | undefined): v is T => list.includes(v as T);

// "Earned", "Staff adjustment", or the raw value for anything the schema adds later.
export function typeLabel(t: Translate, type: string | undefined): string {
  return is(TYPES, type) ? t(`wallet.ty.${type}`) : (type ?? "");
}

// A row's title: the staff reason, else where an earning came from ("Games"), else its type.
export function entryTitle(t: Translate, e: { type?: string; category?: string; reason?: string }): string {
  if (e.reason) return e.reason;
  if (e.type === "earn" && e.category) return sourceLabel(t, e.category);
  return typeLabel(t, e.type);
}

// A slice of "Where points came from": a category, staff adjustments, or Other.
export function sourceLabel(t: Translate, key: string): string {
  return is(SOURCES, key) ? t(`wallet.src.${key}`) : key;
}
