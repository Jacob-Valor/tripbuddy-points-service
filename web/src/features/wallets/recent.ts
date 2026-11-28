import { useMemo, useSyncExternalStore } from "react";

// The wallets staff opened last, newest first: kept in this browser, shown on the lookup page and
// in the sidebar, and forgotten on sign-out (clearRecentWallets, shared machines). Everything about
// the list lives here: its key, its cap, who is told when it changes.
const KEY = "bp-recent-wallets";
const MAX_RECENT = 5;

type Store = Pick<Storage, "getItem" | "setItem" | "removeItem">;

const listeners = new Set<() => void>();
const notify = () => {
  for (const l of listeners) l();
};

// In this tab through `notify`, and in other tabs through the browser's storage event.
function subscribe(listener: () => void): () => void {
  listeners.add(listener);
  addEventListener("storage", listener);
  return () => {
    listeners.delete(listener);
    removeEventListener("storage", listener);
  };
}

export function pushRecent(recent: readonly string[], userId: string): string[] {
  const id = userId.trim();
  if (!id) return [...recent];
  return [id, ...recent.filter((r) => r !== id)].slice(0, MAX_RECENT);
}

function parse(raw: string | null): string[] {
  try {
    const v: unknown = JSON.parse(raw ?? "[]");
    return Array.isArray(v) ? v.filter((x): x is string => typeof x === "string") : [];
  } catch {
    return [];
  }
}

export function readRecent(storage: Pick<Storage, "getItem"> = localStorage): string[] {
  return parse(storage.getItem(KEY));
}

export function rememberWallet(userId: string, storage: Store = localStorage): void {
  try {
    storage.setItem(KEY, JSON.stringify(pushRecent(readRecent(storage), userId)));
  } catch {
    return; // storage full or blocked: history is a convenience, never an error
  }
  notify();
}

export function clearRecentWallets(storage: Store = localStorage): void {
  storage.removeItem(KEY);
  notify();
}

// The list, newest first, at most `limit` of the stored five (the sidebar shows fewer than the lookup page).
export function useRecentWallets(limit = MAX_RECENT): string[] {
  const raw = useSyncExternalStore(
    subscribe,
    () => localStorage.getItem(KEY),
    () => null,
  );
  return useMemo(() => parse(raw).slice(0, limit), [raw, limit]);
}
