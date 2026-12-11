import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toApiError } from "../../lib/api/errors";
import { points, unwrap } from "../../lib/api/points-client";
import {
  type Batch,
  type BatchKind,
  type Candidates,
  exportFileName,
  type HeldList,
  type Hold,
  type HoldOutcome,
  type Line,
} from "./payouts";

// Read only, with the server's lazy expiry first: the build preview, the batches and one batch.
export function useCandidates(month: string | undefined, kind: BatchKind) {
  return useQuery({
    queryKey: ["payout-candidates", month ?? null, kind],
    queryFn: () =>
      unwrap<Candidates>(points.GET("/api/v1/admin/payouts/candidates", { params: { query: { month: month ?? "", kind } } })),
    enabled: !!month,
  });
}

export function useBatches() {
  return useQuery({
    queryKey: ["payout-batches"],
    queryFn: () => unwrap<Batch[]>(points.GET("/api/v1/admin/payouts", { params: { query: { limit: 200 } } })),
  });
}

export function useBatch(id: string) {
  return useQuery({
    queryKey: ["payout-batch", id],
    queryFn: () => unwrap<Batch>(points.GET("/api/v1/admin/payouts/{id}", { params: { path: { id } } })),
  });
}

export function useHolds() {
  return useQuery({ queryKey: ["payout-holds"], queryFn: () => unwrap<HeldList>(points.GET("/api/v1/admin/payouts/holds")) });
}

// After any write or refusal every payout view is read again: the screen never shows a line or a
// total the server did not answer.
function useRefresh() {
  const qc = useQueryClient();
  return () =>
    Promise.all(
      ["payout-candidates", "payout-batches", "payout-batch", "payout-holds"].map((k) => qc.invalidateQueries({ queryKey: [k] })),
    );
}

export function useBuild() {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: (body: { month: string; kind: BatchKind }) => unwrap<Batch>(points.POST("/api/v1/admin/payouts", { body })),
    onSettled: () => refresh(),
  });
}

// The approver sends the total they saw; the server stores it as the approved total.
export function useApprove() {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: (v: { id: string; total: number }) =>
      unwrap<Batch>(
        points.POST("/api/v1/admin/payouts/{id}/approve", {
          params: { path: { id: v.id } },
          body: { expected_total_lak: v.total },
        }),
      ),
    onSettled: () => refresh(),
  });
}

// Also the requester's Withdraw: the server answers status "withdrawn" then.
export function useReject() {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: (v: { id: string; reason: string }) =>
      unwrap<Batch>(
        points.POST("/api/v1/admin/payouts/{id}/reject", { params: { path: { id: v.id } }, body: { reason: v.reason } }),
      ),
    onSettled: () => refresh(),
  });
}

export function useRecordPaid() {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: (v: { id: string; user: string; bank_reference: string; confirm_reason?: string }) =>
      unwrap<Line>(
        points.POST("/api/v1/admin/payouts/{id}/lines/{user_id}/paid", {
          params: { path: { id: v.id, user_id: v.user } },
          body: { bank_reference: v.bank_reference, confirm_reason: v.confirm_reason },
        }),
      ),
    onSettled: () => refresh(),
  });
}

export function useRecordFailed() {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: (v: { id: string; user: string; reason: string }) =>
      unwrap<Line>(
        points.POST("/api/v1/admin/payouts/{id}/lines/{user_id}/failed", {
          params: { path: { id: v.id, user_id: v.user } },
          body: { reason: v.reason },
        }),
      ),
    onSettled: () => refresh(),
  });
}

export function usePlaceHold() {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: (body: { user_id: string; reason: string }) => unwrap<Hold>(points.POST("/api/v1/admin/payouts/holds", { body })),
    onSettled: () => refresh(),
  });
}

export function useReleaseHold() {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: (v: { id: string; body: { outcome: HoldOutcome; reason: string; request_id?: string } }) =>
      unwrap<Hold>(points.POST("/api/v1/admin/payouts/holds/{id}/release", { params: { path: { id: v.id } }, body: v.body })),
    onSettled: () => refresh(),
  });
}

// Downloads the batch's file (fresh sign-in: the points client asks for the code and retries). Every
// download stores an export row and may cancel lines, so the batch is read again either way.
export function useDownload() {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: async (b: Pick<Batch, "id" | "period_month">) => {
      const { data, error, response } = await points.GET("/api/v1/admin/payouts/{id}/export.csv", {
        params: { path: { id: b.id } },
        parseAs: "blob",
      });
      if (!response.ok || !data) throw toApiError(response, error);
      const a = document.createElement("a");
      a.href = URL.createObjectURL(data as Blob);
      a.download = exportFileName(response.headers.get("Content-Disposition"), b);
      a.click();
      URL.revokeObjectURL(a.href);
    },
    onSettled: () => refresh(),
  });
}
