import type { Adjustment } from "./api";

export type AdjustmentStatus = Adjustment["status"];
export const STATUSES: AdjustmentStatus[] = ["pending", "approved", "rejected"];

export function countByStatus(list: Adjustment[]): Record<AdjustmentStatus | "all", number> {
  const n = { all: list.length, pending: 0, approved: 0, rejected: 0 };
  for (const a of list) n[a.status]++;
  return n;
}

export function filterAdjustments(
  list: Adjustment[],
  { status, text }: { status: AdjustmentStatus | undefined; text: string },
): Adjustment[] {
  const needle = text.trim().toLowerCase();
  return list.filter(
    (a) =>
      (!status || a.status === status) &&
      (!needle || a.user_id.toLowerCase().includes(needle) || a.reason.toLowerCase().includes(needle)),
  );
}
