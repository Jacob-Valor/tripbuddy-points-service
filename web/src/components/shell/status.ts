// What the sidebar's status line may claim. It names the open alerts, but "checked X ago" covers
// all three counts the sidebar shows (alerts, waiting adjustments, switches off), so it is as old
// as the oldest one that loaded. `capped`: the list was fetched up to its maximum page, so a full
// page may hide more.
export type CountState = { n: number | undefined; failed: boolean; at: number; capped: boolean };
export type SidebarStatus = { state: "checking" } | { state: "unknown" } | { state: "open" | "clear"; open: number; at: number };

export function sidebarStatus(c: { alerts: CountState; pending: CountState; off: CountState }): SidebarStatus {
  const all = [c.alerts, c.pending, c.off];
  // No verdict until every count has answered, so "checked" never covers one count of three.
  if (all.some((x) => x.n === undefined && !x.failed)) return { state: "checking" };
  // Without the alerts there is nothing to say "checked" about.
  if (c.alerts.failed || c.alerts.n === undefined) return { state: "unknown" };
  const at = Math.min(...all.filter((x) => !x.failed).map((x) => x.at));
  return { state: c.alerts.n > 0 ? "open" : "clear", open: c.alerts.n, at };
}

// "3", or "200+" for a count that reached its list's maximum: the same words wherever the count shows.
export function countText(c: CountState): string {
  return `${c.n ?? 0}${c.capped ? "+" : ""}`;
}
