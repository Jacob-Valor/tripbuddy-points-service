// "G then a letter" page jumps. The caller ignores keys typed into fields or with modifiers, and
// only navigates to pages the session can see (the route guards check again).
export const GOTO_WINDOW_MS = 1500;

const TARGETS: Record<string, string> = {
  o: "/",
  l: "/alerts",
  a: "/adjustments",
  w: "/wallets",
  k: "/kill-switches",
  r: "/reports",
};

// The letter for a key press: the one printed on the key on Latin layouts (AZERTY's A is KeyQ),
// and the physical key otherwise, so a Lao layout (where e.key is a Lao letter) works too.
export function gotoKey(e: { code: string; key: string }): string {
  if (/^[a-z]$/i.test(e.key)) return e.key.toLowerCase();
  return /^Key[A-Z]$/.test(e.code) ? e.code.slice(3).toLowerCase() : e.key;
}

// The key for each page, for hints ("G then L").
export const GOTO_KEYS: Record<string, string> = Object.fromEntries(
  Object.entries(TARGETS).map(([k, to]) => [to, k.toUpperCase()]),
);

export type GotoState = { armedAt: number | null };

export function nextGoto(state: GotoState, key: string, now: number): GotoState & { to?: string } {
  const k = key.toLowerCase();
  if (k === "g") return { armedAt: now };
  if (state.armedAt === null || now - state.armedAt > GOTO_WINDOW_MS) return { armedAt: null };
  const to = TARGETS[k];
  return to ? { armedAt: null, to } : { armedAt: null };
}
