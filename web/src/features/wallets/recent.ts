import { useEffect, useState } from "react";
import { pushRecent, RECENT_KEY } from "./filter";

// The wallets staff opened last, newest first. Shown on the lookup page and in the sidebar; the
// sidebar listens for RECENT_EVENT so it updates as soon as a wallet opens. Cleared on sign-out.
export const RECENT_EVENT = "bp-recent-wallets";

type Readable = Pick<Storage, "getItem">;

export function readRecent(storage: Readable): string[] {
  try {
    const v: unknown = JSON.parse(storage.getItem(RECENT_KEY) ?? "[]");
    return Array.isArray(v) ? v.filter((x): x is string => typeof x === "string") : [];
  } catch {
    return [];
  }
}

export function rememberWallet(storage: Pick<Storage, "getItem" | "setItem">, userId: string, notify: () => void): void {
  try {
    storage.setItem(RECENT_KEY, JSON.stringify(pushRecent(readRecent(storage), userId)));
  } catch {
    return; // storage full or blocked: history is a convenience, never an error
  }
  notify();
}

export function useRecentWallets(): string[] {
  const [list, setList] = useState(() => readRecent(localStorage));
  useEffect(() => {
    const update = () => setList(readRecent(localStorage));
    addEventListener(RECENT_EVENT, update);
    addEventListener("storage", update); // other tabs
    return () => {
      removeEventListener(RECENT_EVENT, update);
      removeEventListener("storage", update);
    };
  }, []);
  return list;
}
