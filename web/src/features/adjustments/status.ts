import type { Adjustment, AdjustmentStatus } from "./api";

// The contract's maximum page (`limit`, maximum: 200; the server's default is 50), newest first.
// It is also the largest count shown as a number: a full page may hide more ("200+").
export const LIST_LIMIT = 200;

// Status and member are the server's filters: filtering a capped page in the browser lost older
// requests. Every view of one filter and size shares a cache entry (the sidebar badge, the Pending tab);
// a view that shows only a few rows asks for that many.
export function adjustmentsQuery(status: AdjustmentStatus | undefined, userId?: string, limit: number = LIST_LIMIT) {
  const user = userId?.trim() || null;
  return {
    queryKey: ["adjustments", { status: status ?? null, user, limit }] as const,
    params: {
      ...(status && { status }),
      ...(user && { user_id: user }),
      limit,
    },
  };
}

export function filterAdjustments(list: Adjustment[], text: string): Adjustment[] {
  const needle = text.trim().toLowerCase();
  if (!needle) return list;
  return list.filter((a) => a.user_id.toLowerCase().includes(needle) || a.reason.toLowerCase().includes(needle));
}
