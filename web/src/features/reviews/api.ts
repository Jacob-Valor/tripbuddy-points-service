import { queryOptions, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import type { components } from "../../lib/api/generated/admin";
import { points, unwrap } from "../../lib/api/points-client";
import { reviewsQuery } from "./status";

export type Review = components["schemas"]["Review"];
export type ReviewDecision = components["schemas"]["ReviewDecision"];
export type ReviewQueue = components["schemas"]["ReviewQueue"];
export type ReviewStatus = components["schemas"]["ReviewStatus"];
export type ReviewFlag = components["schemas"]["ReviewFlag"];

function reviewsOptions(kind?: ReviewQueue, limit?: number) {
  const { queryKey, params } = reviewsQuery(kind, limit);
  return queryOptions({
    queryKey,
    queryFn: () => unwrap<Review[]>(points.GET("/api/v1/admin/reviews", { params: { query: params } })),
  });
}

// The queue, earliest due first; kept as fresh as the alerts (review_queue_old at 36 h, review_escalated
// at the 48 h due time, review_spotcheck_late at 5 days), so "Overdue" is at most a minute stale.
export function useReviews(kind?: ReviewQueue) {
  return useQuery({ ...reviewsOptions(kind), refetchInterval: 60_000 });
}

export function useReview(id: string | undefined) {
  return useQuery({
    queryKey: ["review", id],
    queryFn: () => unwrap<Review>(points.GET("/api/v1/admin/reviews/{id}", { params: { path: { id: id ?? "" } } })),
    enabled: !!id,
  });
}

// After any decision the queue, the review and the member's wallet are read again from the server
// (approving a flagged review pays, rejecting a spot-check item takes points back).
function useInvalidate() {
  const qc = useQueryClient();
  return (d: ReviewDecision) =>
    Promise.all([
      qc.invalidateQueries({ queryKey: ["reviews"] }),
      qc.invalidateQueries({ queryKey: ["review", d.review.review_id] }),
      qc.invalidateQueries({ queryKey: ["wallet", d.review.user_id] }),
    ]);
}

// A refused decision (REVIEW_NOT_IN_QUEUE: someone else decided it, or the member deleted it) means
// the screen showed a stale queue: the queue and the review are read again.
function useRefreshAfterRefusal() {
  const qc = useQueryClient();
  return (id: string) =>
    Promise.all([qc.invalidateQueries({ queryKey: ["reviews"] }), qc.invalidateQueries({ queryKey: ["review", id] })]);
}

// reason omitted: the server records its default ("approved in the review queue").
export function useApproveReview() {
  const invalidate = useInvalidate();
  const refresh = useRefreshAfterRefusal();
  return useMutation({
    mutationFn: (v: { id: string; reason?: string }) =>
      unwrap<ReviewDecision>(
        points.POST("/api/v1/admin/reviews/{id}/approve", {
          params: { path: { id: v.id } },
          body: v.reason ? { reason: v.reason } : {},
        }),
      ),
    onSuccess: invalidate,
    onError: (_e, v) => refresh(v.id),
  });
}

export function useRejectReview() {
  const invalidate = useInvalidate();
  const refresh = useRefreshAfterRefusal();
  return useMutation({
    mutationFn: (v: { id: string; reason: string }) =>
      unwrap<ReviewDecision>(
        points.POST("/api/v1/admin/reviews/{id}/reject", { params: { path: { id: v.id } }, body: { reason: v.reason } }),
      ),
    onSuccess: invalidate,
    onError: (_e, v) => refresh(v.id),
  });
}
