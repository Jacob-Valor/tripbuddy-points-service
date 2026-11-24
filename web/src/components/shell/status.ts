// What the sidebar's status line may claim. It names the open alerts, but "checked X ago" covers
// all three counts the sidebar shows (alerts, waiting adjustments, switches off), so it is as old
// as the oldest one that loaded.
export type CountState = { n: number | undefined; failed: boolean; at: number };
export type SidebarStatus =
  | { state: "checking" }
  | { state: "unknown"; at: number }
  | { state: "open" | "clear"; open: number; at: number };

export function sidebarStatus(c: { alerts: CountState; pending: CountState; off: CountState }): SidebarStatus {
  const loaded = [c.alerts, c.pending, c.off].filter((x) => x.n !== undefined && !x.failed);
  const at = loaded.length ? Math.min(...loaded.map((x) => x.at)) : 0;
  if (c.alerts.failed) return { state: "unknown", at };
  if (c.alerts.n === undefined) return { state: "checking" };
  return { state: c.alerts.n > 0 ? "open" : "clear", open: c.alerts.n, at };
}

// Lists are fetched up to the contract maximum; a full page may hide more.
export function countText(n: number, cap: number): string {
  return n >= cap ? `${cap}+` : String(n);
}
