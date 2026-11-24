import { useQuery } from "@tanstack/react-query";
import type { components } from "../../lib/api/generated/admin";
import { points, unwrap } from "../../lib/api/points-client";

type Alert = components["schemas"]["Alert"];
type Adjustment = components["schemas"]["Adjustment"];

export function useOpenAlerts() {
  return useQuery({
    queryKey: ["alerts"],
    queryFn: async () => (await unwrap<Alert[]>(points.GET("/api/v1/admin/alerts"))).filter((a) => !a.resolved),
  });
}

export function usePendingAdjustments() {
  return useQuery({
    queryKey: ["adjustments", { status: "pending" }],
    queryFn: () => unwrap<Adjustment[]>(points.GET("/api/v1/admin/adjustments", { params: { query: { status: "pending" } } })),
  });
}
