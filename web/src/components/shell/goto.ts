// "G then a letter" page jumps. The caller ignores keys typed into fields or with modifiers, and
// only navigates to pages the session can see (the route guards check again).
export const GOTO_WINDOW_MS = 1500;

const TARGETS: Record<string, string> = {
  o: "/",
  a: "/adjustments",
  w: "/wallets",
  k: "/kill-switches",
  r: "/reports",
};

export type GotoState = { armedAt: number | null };

export function nextGoto(state: GotoState, key: string, now: number): GotoState & { to?: string } {
  const k = key.toLowerCase();
  if (k === "g") return { armedAt: now };
  if (state.armedAt === null || now - state.armedAt > GOTO_WINDOW_MS) return { armedAt: null };
  const to = TARGETS[k];
  return to ? { armedAt: null, to } : { armedAt: null };
}
