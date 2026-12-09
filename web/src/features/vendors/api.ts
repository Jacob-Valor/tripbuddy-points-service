import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { toApiError } from "../../lib/api/errors";
import { points, unwrap } from "../../lib/api/points-client";
import type { PaymentBody, Vendor, VendorDispute, VendorPayment, VendorPaymentStatus, VendorStatement } from "./vendors";

export function useVendors() {
  return useQuery({ queryKey: ["vendors"], queryFn: () => unwrap<Vendor[]>(points.GET("/api/v1/admin/vendors")) });
}

export function useVendorStatement(vendor: string, month: string | undefined) {
  return useQuery({
    queryKey: ["vendor-statement", vendor, month ?? null],
    queryFn: () =>
      unwrap<VendorStatement>(
        points.GET("/api/v1/admin/vendors/{id}/statement", { params: { path: { id: vendor }, query: { month: month ?? "" } } }),
      ),
    enabled: !!month,
  });
}

export function useVendorPayments(status?: VendorPaymentStatus) {
  return useQuery({
    queryKey: ["vendor-payments", status ?? null],
    queryFn: () =>
      unwrap<VendorPayment[]>(points.GET("/api/v1/admin/vendor-payments", { params: { query: status ? { status } : {} } })),
    refetchInterval: 60_000,
  });
}

export function useVendorDisputes(vendor: string) {
  return useQuery({
    queryKey: ["vendor-disputes", vendor],
    queryFn: () =>
      unwrap<VendorDispute[]>(points.GET("/api/v1/admin/vendor-disputes", { params: { query: { vendor_id: vendor } } })),
  });
}

// After any write, or a refusal (the screen may show a stale balance), every vendor view is read
// again: no optimistic update ever shows a refused payment.
function useRefresh() {
  const qc = useQueryClient();
  return () =>
    Promise.all(
      ["vendors", "vendor-statement", "vendor-payments", "vendor-disputes"].map((k) => qc.invalidateQueries({ queryKey: [k] })),
    );
}

export function useRequestVendorPayment() {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: (body: PaymentBody) => unwrap<VendorPayment>(points.POST("/api/v1/admin/vendor-payments", { body })),
    onSettled: () => refresh(),
  });
}

export function useApproveVendorPayment() {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: (id: string) =>
      unwrap<VendorPayment>(points.POST("/api/v1/admin/vendor-payments/{id}/approve", { params: { path: { id } }, body: {} })),
    onSettled: () => refresh(),
  });
}

// Also the requester's Withdraw: the server answers status "withdrawn" then.
export function useRejectVendorPayment() {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: (v: { id: string; reason: string }) =>
      unwrap<VendorPayment>(
        points.POST("/api/v1/admin/vendor-payments/{id}/reject", { params: { path: { id: v.id } }, body: { reason: v.reason } }),
      ),
    onSettled: () => refresh(),
  });
}

export function useOpenVendorDispute() {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: (body: { vendor_id: string; month: string; voucher_id?: number; reason: string }) =>
      unwrap<VendorDispute>(points.POST("/api/v1/admin/vendor-disputes", { body })),
    onSettled: () => refresh(),
  });
}

export function useCloseVendorDispute() {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: (v: { id: string; reason: string }) =>
      unwrap<VendorDispute>(
        points.POST("/api/v1/admin/vendor-disputes/{id}/close", { params: { path: { id: v.id } }, body: { reason: v.reason } }),
      ),
    onSettled: () => refresh(),
  });
}

// Saves the statement CSV Finance sends the vendor.
export async function downloadVendorStatement(vendor: string, month: string): Promise<void> {
  const { data, error, response } = await points.GET("/api/v1/admin/vendors/{id}/statement.csv", {
    params: { path: { id: vendor }, query: { month } },
    parseAs: "blob",
  });
  if (!response.ok || !data) throw toApiError(response, error);
  const a = document.createElement("a");
  a.href = URL.createObjectURL(data as Blob);
  a.download = `vendor-statement-${vendor}-${month}.csv`;
  a.click();
  URL.revokeObjectURL(a.href);
}
