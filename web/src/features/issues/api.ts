import { queryOptions, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import type { components } from "../../lib/api/generated/admin";
import { points, unwrap } from "../../lib/api/points-client";
import { issuesQuery } from "./status";

export type Issue = components["schemas"]["IssueRequest"];
export type IssueKind = components["schemas"]["IssueKind"];
export type IssueStatus = components["schemas"]["IssueStatus"];
export type NewIssueBody = { kind: IssueKind; account_id: string; from_account?: string; amount: number; reason: string };

function issuesOptions(status?: IssueStatus, accountId?: string) {
  const { queryKey, params } = issuesQuery(status, accountId);
  return queryOptions({
    queryKey,
    queryFn: () => unwrap<Issue[]>(points.GET("/api/v1/admin/issues", { params: { query: params } })),
  });
}

export function useIssues(status?: IssueStatus, accountId?: string) {
  return useQuery(issuesOptions(status, accountId));
}

// The sidebar badge and the Pending tab share this query, refetched like the pending adjustments.
export function usePendingIssues({ enabled = true }: { enabled?: boolean } = {}) {
  return useQuery({ ...issuesOptions("pending"), enabled, refetchInterval: 60_000 });
}

export function useIssue(id: string) {
  return useQuery({
    queryKey: ["issue", id],
    queryFn: () => unwrap<Issue>(points.GET("/api/v1/admin/issues/{id}", { params: { path: { id } } })),
  });
}

// After a decision, or a refusal (the screen may have shown a stale status or balance), everything
// that shows a request or a balance is read again: no optimistic update ever shows a refused approval.
function useRefresh() {
  const qc = useQueryClient();
  return (id?: string) =>
    Promise.all([
      qc.invalidateQueries({ queryKey: ["issues"] }),
      qc.invalidateQueries({ queryKey: ["accounts"] }),
      qc.invalidateQueries({ queryKey: ["account"] }),
      qc.invalidateQueries({ queryKey: ["campaign"] }),
      ...(id ? [qc.invalidateQueries({ queryKey: ["issue", id] })] : []),
    ]);
}

export function useCreateIssue() {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: (body: NewIssueBody) => unwrap<Issue>(points.POST("/api/v1/admin/issues", { body })),
    onSuccess: () => refresh(),
  });
}

export function useApproveIssue() {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: (id: string) =>
      unwrap<Issue>(points.POST("/api/v1/admin/issues/{id}/approve", { params: { path: { id } }, body: {} })),
    onSettled: (_d, _e, id) => refresh(id),
  });
}

// Also the requester's Withdraw: the server answers status "withdrawn" then.
export function useRejectIssue() {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: (v: { id: string; reason: string }) =>
      unwrap<Issue>(
        points.POST("/api/v1/admin/issues/{id}/reject", { params: { path: { id: v.id } }, body: { reason: v.reason } }),
      ),
    onSettled: (_d, _e, v) => refresh(v.id),
  });
}
