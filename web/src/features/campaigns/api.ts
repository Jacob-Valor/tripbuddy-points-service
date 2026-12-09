import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import type { components } from "../../lib/api/generated/admin";
import { points, unwrap } from "../../lib/api/points-client";

export type Campaign = components["schemas"]["Campaign"];
export type CampaignDetail = components["schemas"]["CampaignDetail"];
export type CampaignEnd = components["schemas"]["CampaignEnd"];
export type CampaignStatus = components["schemas"]["CampaignStatus"];
export type NewCampaignBody = {
  sponsor_account: string;
  activity: string;
  quota_per_user_day: number;
  points_per_action: number;
  starts_at: string;
  ends_at: string;
};

export function useCampaigns(status?: CampaignStatus, { enabled = true }: { enabled?: boolean } = {}) {
  return useQuery({
    queryKey: ["campaigns", { status: status ?? null }],
    queryFn: () => unwrap<Campaign[]>(points.GET("/api/v1/admin/campaigns", { params: { query: status ? { status } : {} } })),
    enabled,
  });
}

export function useCampaign(id: string) {
  return useQuery({
    queryKey: ["campaign", id],
    queryFn: () => unwrap<CampaignDetail>(points.GET("/api/v1/admin/campaigns/{id}", { params: { path: { id } } })),
  });
}

// Creating or ending a campaign changes the lists, the campaign, and (ending) the issue log; the
// accounts are read again too (a refund request is now pending on the sponsor).
function useRefresh() {
  const qc = useQueryClient();
  return () =>
    Promise.all(["campaigns", "campaign", "issues", "accounts", "account"].map((k) => qc.invalidateQueries({ queryKey: [k] })));
}

export function useCreateCampaign() {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: (body: NewCampaignBody) => unwrap<Campaign>(points.POST("/api/v1/admin/campaigns", { body })),
    onSuccess: refresh,
  });
}

export function useEndCampaign() {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: (v: { id: string; reason: string }) =>
      unwrap<CampaignEnd>(
        points.POST("/api/v1/admin/campaigns/{id}/end", { params: { path: { id: v.id } }, body: { reason: v.reason } }),
      ),
    onSettled: refresh,
  });
}
