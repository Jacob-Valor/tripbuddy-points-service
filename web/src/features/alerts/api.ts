import { useQuery } from "@tanstack/react-query";
import type { components } from "../../lib/api/generated/admin";
import { points, unwrap } from "../../lib/api/points-client";

export type Alert = components["schemas"]["Alert"];

export function useAlerts() {
  return useQuery({
    queryKey: ["alerts"],
    queryFn: () => unwrap<Alert[]>(points.GET("/api/v1/admin/alerts")),
    refetchInterval: 60_000,
  });
}
