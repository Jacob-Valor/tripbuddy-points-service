import type { Adjustment } from "./api";

export type AdjustmentStatus = Adjustment["status"];
export const STATUSES: AdjustmentStatus[] = ["pending", "approved", "rejected"];

// The contract's maximum page. The server's default is 50, newest first.
export const LIST_LIMIT = 200;

// Status is the server's filter: filtering a capped page in the browser lost older pending
// requests. Every view of one status shares a cache entry (the sidebar badge, the Pending tab).
export function adjustmentsQuery(status: AdjustmentStatus | undefined) {
  return {
    queryKey: ["adjustments", { status: status ?? null }] as const,
    params: status ? { status, limit: LIST_LIMIT } : { limit: LIST_LIMIT },
  };
}

export function filterAdjustments(list: Adjustment[], text: string): Adjustment[] {
  const needle = text.trim().toLowerCase();
  if (!needle) return list;
  return list.filter((a) => a.user_id.toLowerCase().includes(needle) || a.reason.toLowerCase().includes(needle));
}
