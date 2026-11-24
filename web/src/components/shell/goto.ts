import { NAV_ITEMS, type NavPath } from "./nav";

// "G then a letter" page jumps. The caller ignores keys typed into fields or with modifiers, and
// only navigates to pages the session can see (the route guards check again). The letters belong to
// the pages in the nav table.
const GOTO_WINDOW_MS = 1500;

const TARGETS = new Map<string, NavPath>(NAV_ITEMS.map((i) => [i.goto, i.to]));

// The letter for a key press: the one printed on the key on Latin layouts (AZERTY's A is KeyQ),
// and the physical key otherwise, so a Lao layout (where e.key is a Lao letter) works too.
export function gotoKey(e: { code: string; key: string }): string {
  if (/^[a-z]$/i.test(e.key)) return e.key.toLowerCase();
  return /^Key[A-Z]$/.test(e.code) ? e.code.slice(3).toLowerCase() : e.key;
}

export type GotoState = { armedAt: number | null };

export function nextGoto(state: GotoState, key: string, now: number): GotoState & { to?: NavPath } {
  const k = key.toLowerCase();
  if (k === "g") return { armedAt: now };
  if (state.armedAt === null || now - state.armedAt > GOTO_WINDOW_MS) return { armedAt: null };
  const to = TARGETS.get(k);
  return to ? { armedAt: null, to } : { armedAt: null };
}
