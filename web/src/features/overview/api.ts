import { useQuery } from "@tanstack/react-query";
import type { components } from "../../lib/api/generated/admin";
import { points, unwrap } from "../../lib/api/points-client";
import { adjustmentsQuery } from "../adjustments/status";

type Adjustment = components["schemas"]["Adjustment"];

// The same query as the Pending tab, so the sidebar badge and the tab always agree.
export function usePendingAdjustments({ enabled = true }: { enabled?: boolean } = {}) {
  const { queryKey, params } = adjustmentsQuery("pending");
  return useQuery({
    queryKey,
    enabled,
    queryFn: () => unwrap<Adjustment[]>(points.GET("/api/v1/admin/adjustments", { params: { query: params } })),
    // The sidebar badge a second approver watches: kept as fresh as the alerts.
    refetchInterval: 60_000,
  });
}
