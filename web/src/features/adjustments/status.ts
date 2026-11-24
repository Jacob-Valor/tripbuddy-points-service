import type { Adjustment } from "./api";

export type AdjustmentStatus = Adjustment["status"];
export const STATUSES: AdjustmentStatus[] = ["pending", "approved", "rejected"];

// The contract's maximum page. The server's default is 50, newest first.
export const LIST_LIMIT = 200;

// Status and member are the server's filters: filtering a capped page in the browser lost older
// requests. Every view of one filter shares a cache entry (the sidebar badge, the Pending tab).
export function adjustmentsQuery(status: AdjustmentStatus | undefined, userId?: string) {
  const user = userId?.trim() || null;
  return {
    queryKey: ["adjustments", { status: status ?? null, user }] as const,
    params: {
      ...(status && { status }),
      ...(user && { user_id: user }),
      limit: LIST_LIMIT,
    },
  };
}

export function filterAdjustments(list: Adjustment[], text: string): Adjustment[] {
  const needle = text.trim().toLowerCase();
  if (!needle) return list;
  return list.filter((a) => a.user_id.toLowerCase().includes(needle) || a.reason.toLowerCase().includes(needle));
}
