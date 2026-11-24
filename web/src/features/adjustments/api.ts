import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import type { components } from "../../lib/api/generated/admin";
import { points, unwrap } from "../../lib/api/points-client";
import { type AdjustmentStatus, adjustmentsQuery } from "./status";

export type Adjustment = components["schemas"]["Adjustment"];

export function useAdjustments(status?: AdjustmentStatus, userId?: string) {
  const { queryKey, params } = adjustmentsQuery(status, userId);
  return useQuery({
    queryKey,
    queryFn: () => unwrap<Adjustment[]>(points.GET("/api/v1/admin/adjustments", { params: { query: params } })),
  });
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
  return useMutation({
    mutationFn: (id: string) =>
      unwrap<Adjustment>(points.POST("/api/v1/admin/adjustments/{id}/approve", { params: { path: { id } }, body: {} })),
    onSuccess: invalidate,
  });
}

export function useReject() {
  const invalidate = useInvalidate();
  return useMutation({
    mutationFn: (v: { id: string; reason: string }) =>
      unwrap<Adjustment>(
        points.POST("/api/v1/admin/adjustments/{id}/reject", { params: { path: { id: v.id } }, body: { reason: v.reason } }),
      ),
    onSuccess: invalidate,
  });
}
