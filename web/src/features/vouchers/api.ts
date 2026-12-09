import { keepPreviousData, queryOptions, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import type { components } from "../../lib/api/generated/admin";
import { points, unwrap } from "../../lib/api/points-client";
import { refundsQuery } from "./status";

export type Voucher = components["schemas"]["Voucher"];
export type VoucherStatus = components["schemas"]["VoucherStatus"];
export type VoucherDetail = components["schemas"]["VoucherDetail"];
export type VoucherScan = components["schemas"]["VoucherScan"];
export type VoucherRefund = components["schemas"]["VoucherRefund"];
export type RefundStatus = components["schemas"]["AdjustmentStatus"];
export type Reward = components["schemas"]["Reward"];
export type VendorStaff = components["schemas"]["VendorStaff"];
type VoucherPage = components["schemas"]["StaffVoucherPage"];
type RewardPage = components["schemas"]["RewardPage"];

export function useVoucher(id: string) {
  return useQuery({
    queryKey: ["voucher", id],
    queryFn: () => unwrap<VoucherDetail>(points.GET("/api/v1/admin/vouchers/{id}", { params: { path: { id } } })),
  });
}

// The lookup's code search: resolved once, then the page shows the voucher by id.
export function fetchVoucherByCode(code: string) {
  return unwrap<VoucherDetail>(points.GET("/api/v1/admin/vouchers/by-code/{code}", { params: { path: { code } } }));
}

export function useUserVouchers(userId: string | undefined, before?: number) {
  return useQuery({
    queryKey: ["vouchers", { user: userId ?? null, before: before ?? null }],
    queryFn: () =>
      unwrap<VoucherPage>(
        points.GET("/api/v1/admin/vouchers", { params: { query: { user_id: userId ?? "", ...(before && { before }) } } }),
      ),
    enabled: !!userId,
    placeholderData: keepPreviousData,
  });
}

export function useRewards(vendorId?: string, after?: string) {
  return useQuery({
    queryKey: ["rewards", { vendor: vendorId ?? null, after: after ?? null }],
    queryFn: () =>
      unwrap<RewardPage>(
        points.GET("/api/v1/admin/rewards", {
          params: { query: { ...(vendorId && { vendor_id: vendorId }), ...(after && { after }) } },
        }),
      ),
    placeholderData: keepPreviousData,
  });
}

export function useVendorStaff(vendorId: string) {
  return useQuery({
    queryKey: ["vendor-staff", vendorId],
    queryFn: () =>
      unwrap<VendorStaff[]>(points.GET("/api/v1/admin/vendors/{vendorID}/staff", { params: { path: { vendorID: vendorId } } })),
  });
}

function refundsOptions(status?: RefundStatus, voucherId?: number) {
  const { queryKey, params } = refundsQuery(status, voucherId);
  return queryOptions({
    queryKey,
    queryFn: () => unwrap<VoucherRefund[]>(points.GET("/api/v1/admin/voucher-refunds", { params: { query: params } })),
  });
}

export function useVoucherRefunds(status?: RefundStatus, voucherId?: number) {
  return useQuery(refundsOptions(status, voucherId));
}

// The Pending tab's count, refetched like the other approval queues.
export function usePendingVoucherRefunds() {
  return useQuery({ ...refundsOptions("pending"), refetchInterval: 60_000 });
}

// After any decision or refusal everything that shows a request, a voucher or a balance is read
// again: no optimistic update ever shows a refused approval.
function useRefresh() {
  const qc = useQueryClient();
  return () =>
    Promise.all(["voucher-refunds", "voucher", "vouchers", "wallet"].map((k) => qc.invalidateQueries({ queryKey: [k] })));
}

export function useCreateVoucherRefund() {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: (body: { voucher_id: number; reason: string }) =>
      unwrap<VoucherRefund>(points.POST("/api/v1/admin/voucher-refunds", { body })),
    onSettled: () => refresh(),
  });
}

export function useApproveVoucherRefund() {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: (id: string) =>
      unwrap<VoucherRefund>(points.POST("/api/v1/admin/voucher-refunds/{id}/approve", { params: { path: { id } }, body: {} })),
    onSettled: () => refresh(),
  });
}

// Also the requester's Withdraw: the server answers status "withdrawn" then.
export function useRejectVoucherRefund() {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: (v: { id: string; reason: string }) =>
      unwrap<VoucherRefund>(
        points.POST("/api/v1/admin/voucher-refunds/{id}/reject", { params: { path: { id: v.id } }, body: { reason: v.reason } }),
      ),
    onSettled: () => refresh(),
  });
}
