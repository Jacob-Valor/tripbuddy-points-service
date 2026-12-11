import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import type { components } from "../../lib/api/generated/admin";
import { points, unwrap } from "../../lib/api/points-client";
import type { Adjustment } from "../adjustments/api";

export type CreatorDispute = components["schemas"]["CreatorDispute"];
export type CreatorDisputeDetail = components["schemas"]["CreatorDisputeDetail"];
export type DisputeStatus = components["schemas"]["DisputeStatus"];
export type DisputeChannel = components["schemas"]["DisputeChannel"];
export type CreatorCashKind = components["schemas"]["CreatorCashKind"];

export type DisputeFilters = { status?: DisputeStatus; period_month?: string; user_id?: string; overdue?: boolean };

// Intent 0045 req. 6 (bp.read): the list and one dispute with its statement, request and trail.
export function useDisputes(f: DisputeFilters) {
  const query = {
    status: f.status,
    period_month: f.period_month || undefined,
    user_id: f.user_id || undefined,
    overdue: f.overdue ? ("true" as const) : undefined,
    limit: 200,
  };
  return useQuery({
    queryKey: ["creator-disputes", query],
    queryFn: () => unwrap<CreatorDispute[]>(points.GET("/api/v1/admin/creator-disputes", { params: { query } })),
  });
}

export function useDispute(id: string) {
  return useQuery({
    queryKey: ["creator-dispute", id],
    queryFn: () => unwrap<CreatorDisputeDetail>(points.GET("/api/v1/admin/creator-disputes/{id}", { params: { path: { id } } })),
  });
}

// Every write reads the disputes, the adjustments and the holds again: a correction or a hold
// request shows on all three.
function useInvalidate() {
  const qc = useQueryClient();
  return () =>
    Promise.all([
      qc.invalidateQueries({ queryKey: ["creator-disputes"] }),
      qc.invalidateQueries({ queryKey: ["creator-dispute"] }),
      qc.invalidateQueries({ queryKey: ["adjustments"] }),
      qc.invalidateQueries({ queryKey: ["creator-cash"] }),
    ]);
}

export type NewDispute = {
  user_id: string;
  period_month: string;
  channel: DisputeChannel;
  received_at: string;
  summary: string;
  claimed_lak?: number;
};

export function useOpenDispute() {
  const invalidate = useInvalidate();
  return useMutation({
    mutationFn: (body: NewDispute) => unwrap<CreatorDispute>(points.POST("/api/v1/admin/creator-disputes", { body })),
    onSuccess: invalidate,
  });
}

export function useAnswerDispute() {
  const invalidate = useInvalidate();
  return useMutation({
    mutationFn: (id: string) =>
      unwrap<CreatorDispute>(points.POST("/api/v1/admin/creator-disputes/{id}/answered", { params: { path: { id } } })),
    onSuccess: invalidate,
  });
}

export function useNoChange() {
  const invalidate = useInvalidate();
  return useMutation({
    mutationFn: (v: { id: string; reason: string }) =>
      unwrap<CreatorDispute>(
        points.POST("/api/v1/admin/creator-disputes/{id}/no-change", {
          params: { path: { id: v.id } },
          body: { reason: v.reason },
        }),
      ),
    onSuccess: invalidate,
  });
}

// A creator cash request (req. 9): a dispute's correction, or a hold's release or cancel. It always
// waits for a second person.
export type CashRequest = {
  user_id: string;
  amount?: number;
  reason: string;
  creator_kind: CreatorCashKind;
  dispute_id?: string;
  hold_id?: number;
  corrects_entry_id?: number;
};

export function useCashRequest() {
  const invalidate = useInvalidate();
  return useMutation({
    mutationFn: (v: CashRequest) =>
      unwrap<Adjustment>(points.POST("/api/v1/admin/adjustments", { body: { ...v, target: "creator_cash" } })),
    onSuccess: invalidate,
  });
}
