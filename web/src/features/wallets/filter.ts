import type { Entry } from "./api";

export function filterEntries(entries: Entry[], types: readonly string[]): Entry[] {
  return types.length === 0 ? entries : entries.filter((e) => e.type !== undefined && types.includes(e.type));
}

export const RECENT_KEY = "bp-recent-wallets";
const MAX_RECENT = 5;

export function pushRecent(recent: readonly string[], userId: string): string[] {
  const id = userId.trim();
  if (!id) return [...recent];
  return [id, ...recent.filter((r) => r !== id)].slice(0, MAX_RECENT);
}
