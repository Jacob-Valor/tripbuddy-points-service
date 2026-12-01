import type { Tone } from "../../components/ui/pill";
import type { Adjustment, AdjustmentStatus } from "./api";

// One tone for each status of the contract: a status it adds fails to compile here. Only approved
// moved points; expired and withdrawn closed quietly, rejected was someone's "no".
export const STATUS_TONES: Record<AdjustmentStatus, Tone> = {
  pending: "warn",
  approved: "ok",
  rejected: "bad",
  expired: "neutral",
  withdrawn: "neutral",
};

// The instant a pending request stops being decidable (settings.approval_expiry_hours after it was
// requested); from then on the server stores it as expired and refuses any decision.
export function expiresAt(a: Pick<Adjustment, "requested_at">, hours: number): string {
  return new Date(Date.parse(a.requested_at) + hours * 3_600_000).toISOString();
}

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
