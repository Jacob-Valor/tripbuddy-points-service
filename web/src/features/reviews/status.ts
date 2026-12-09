import type { Tone } from "../../components/ui/pill";
import type { Session } from "../auth/session";
import type { Review, ReviewDecision, ReviewQueue, ReviewStatus } from "./api";
import type { ReviewsKey } from "./i18n";

// One tone for each status of the contract: a status it adds fails to compile here. Flagged waits
// for staff; approved was paid; refused and deleted closed without staff; rejected was staff's "no".
export const STATUS_TONES: Record<ReviewStatus, Tone> = {
  refused: "neutral",
  flagged: "warn",
  approved: "ok",
  rejected: "bad",
  deleted: "neutral",
};

// Flagged items are unpaid and wait for a decision; spot-check items were already paid.
export const QUEUE_TONES: Record<ReviewQueue, Tone> = {
  flagged: "warn",
  spot_check: "neutral",
};

// The contract's maximum page (`limit`, maximum: 200; the server's default is 50), earliest due first.
// A full page may hide more ("200+").
export const LIST_LIMIT = 200;

// The kind is the server's filter; every view of one kind and size shares a cache entry.
export function reviewsQuery(kind: ReviewQueue | undefined, limit: number = LIST_LIMIT) {
  return {
    queryKey: ["reviews", { kind: kind ?? null, limit }] as const,
    params: { ...(kind && { kind }), limit },
  };
}

// Why a queue item is due when it is (Spec §4.4; the server computes due_at and overdue): flagged
// 48 h after it was queued, spot-check 5 days after writing. None out of the queue.
export function dueRule(r: Pick<Review, "queue">): ReviewsKey | undefined {
  return r.queue ? `rev.dueRule.${r.queue}` : undefined;
}

// Only a review that waits in a queue can be decided; anything else the server refuses
// (REVIEW_NOT_IN_QUEUE).
export function isDecidable(r: Pick<Review, "queue">): boolean {
  return r.queue !== undefined;
}

// The signed-in staff member wrote this review (by sub or the pass's app_sub): another person
// decides it; the server refuses both decisions anyway (SELF_ADJUSTMENT, intent 0029).
export function ownReview(r: Pick<Review, "user_id">, s: Pick<Session, "subject" | "appUser"> | null): boolean {
  return !!s && (r.user_id === s.subject || (s.appUser !== "" && r.user_id === s.appUser));
}

// What Approve and Reject will do to this review, said before staff confirm.
export function approveEffect(r: Pick<Review, "queue">): ReviewsKey {
  return r.queue === "spot_check" ? "rev.effect.approveSpot" : "rev.effect.approveFlagged";
}
export function rejectEffect(r: Pick<Review, "queue">): ReviewsKey {
  return r.queue === "spot_check" ? "rev.effect.rejectSpot" : "rev.effect.rejectFlagged";
}

// What the server did, in words for the toast: the decision's outcome and the points it moved.
export function decisionMessage(d: ReviewDecision): { key: ReviewsKey; vars?: Record<string, number | string> } {
  const n = Math.abs(d.amount);
  const off = d.written_off ?? 0;
  switch (d.outcome) {
    case undefined:
      return { key: "rev.done.spotChecked" };
    case "awarded":
      return { key: "rev.done.paid", vars: { n } };
    case "taken_back":
      return off > 0 ? { key: "rev.done.takenBackWrittenOff", vars: { n, off } } : { key: "rev.done.takenBack", vars: { n } };
    case "daily_cap_reached":
    case "user_banned":
    case "not_eligible":
      return { key: "rev.done.approvedUnpaid", vars: { outcome: d.outcome } };
    default:
      return { key: "rev.done.rejected" };
  }
}

// Refusals that mean something on this screen beyond the server's words.
const HINTS: Partial<Record<string, ReviewsKey>> = {
  EARN_PAUSED: "rev.hint.earnPaused",
  REVIEW_NOT_IN_QUEUE: "rev.hint.notInQueue",
};
export function refusalHint(code: string | undefined): ReviewsKey | undefined {
  return code ? HINTS[code] : undefined;
}

export function filterReviews(list: Review[], text: string): Review[] {
  const needle = text.trim().toLowerCase();
  if (!needle) return list;
  return list.filter(
    (r) =>
      r.user_id.toLowerCase().includes(needle) ||
      r.review_id.toLowerCase().includes(needle) ||
      (r.place_id ?? "").toLowerCase().includes(needle),
  );
}
