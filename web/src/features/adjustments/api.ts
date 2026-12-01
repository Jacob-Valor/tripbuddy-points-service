import { queryOptions, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import type { components } from "../../lib/api/generated/admin";
import { points, unwrap } from "../../lib/api/points-client";
import { adjustmentsQuery } from "./status";

export type Adjustment = components["schemas"]["Adjustment"];
export type AdjustmentStatus = components["schemas"]["AdjustmentStatus"];

// Every view of one filter shares this query (and so its cache entry): the Pending tab, the sidebar
// badge and the overview tile cannot disagree about what was asked.
function adjustmentsOptions(status?: AdjustmentStatus, userId?: string, limit?: number) {
  const { queryKey, params } = adjustmentsQuery(status, userId, limit);
  return queryOptions({
    queryKey,
    queryFn: () => unwrap<Adjustment[]>(points.GET("/api/v1/admin/adjustments", { params: { query: params } })),
  });
}

// limit: how many newest rows the caller shows; omitted, the contract's maximum page.
export function useAdjustments(status?: AdjustmentStatus, userId?: string, limit?: number) {
  return useQuery(adjustmentsOptions(status, userId, limit));
}

// The Pending query, kept as fresh as the alerts: the badge a second approver watches.
export function usePendingAdjustments({ enabled = true }: { enabled?: boolean } = {}) {
  return useQuery({ ...adjustmentsOptions("pending"), enabled, refetchInterval: 60_000 });
}

export function useAdjustment(id: string) {
  return useQuery({
    queryKey: ["adjustment", id],
    queryFn: () => unwrap<Adjustment>(points.GET("/api/v1/admin/adjustments/{id}", { params: { path: { id } } })),
  });
}

// After any decision the lists, the adjustment and the user's wallet are read again from the server.
function useInvalidate() {
  const qc = useQueryClient();
  return (a: Adjustment) =>
    Promise.all([
      qc.invalidateQueries({ queryKey: ["adjustments"] }),
      qc.invalidateQueries({ queryKey: ["adjustment", a.id] }),
      qc.invalidateQueries({ queryKey: ["wallet", a.user_id] }),
    ]);
}

// A refused decision (ALREADY_DECIDED, ADJUSTMENT_EXPIRED: the server stored the expiry) means the
// screen showed a stale status: the lists and the adjustment are read again.
function useRefreshAfterRefusal() {
  const qc = useQueryClient();
  return (id: string) =>
    Promise.all([qc.invalidateQueries({ queryKey: ["adjustments"] }), qc.invalidateQueries({ queryKey: ["adjustment", id] })]);
}

export function useCreateAdjustment() {
  const invalidate = useInvalidate();
  return useMutation({
    mutationFn: (body: { user_id: string; amount: number; reason: string }) =>
      unwrap<Adjustment>(points.POST("/api/v1/admin/adjustments", { body })),
    onSuccess: invalidate,
  });
}

export function useApprove() {
  const invalidate = useInvalidate();
  const refresh = useRefreshAfterRefusal();
  return useMutation({
    mutationFn: (id: string) =>
      unwrap<Adjustment>(points.POST("/api/v1/admin/adjustments/{id}/approve", { params: { path: { id } }, body: {} })),
    onSuccess: invalidate,
    onError: (_e, id) => refresh(id),
  });
}

// Also the requester's Withdraw: the server answers status "withdrawn" then.
export function useReject() {
  const invalidate = useInvalidate();
  const refresh = useRefreshAfterRefusal();
  return useMutation({
    mutationFn: (v: { id: string; reason: string }) =>
      unwrap<Adjustment>(
        points.POST("/api/v1/admin/adjustments/{id}/reject", { params: { path: { id: v.id } }, body: { reason: v.reason } }),
      ),
    onSuccess: invalidate,
    onError: (_e, v) => refresh(v.id),
  });
}
