import { useQuery } from "@tanstack/react-query";
import type { components } from "../../lib/api/generated/admin";
import { points, unwrap } from "../../lib/api/points-client";

export type Alert = components["schemas"]["Alert"];

// One query for every alerts view. Views that need a subset use `select`, so the cache always
// holds the full list (two queryFns on one key made the Alerts page depend on who fetched first).
const alertsQuery = {
  queryKey: ["alerts"],
  queryFn: () => unwrap<Alert[]>(points.GET("/api/v1/admin/alerts")),
  refetchInterval: 60_000,
};

export function useAlerts() {
  return useQuery(alertsQuery);
}

const openOnly = (all: Alert[]) => all.filter((a) => !a.resolved);

export function useOpenAlerts({ enabled = true }: { enabled?: boolean } = {}) {
  return useQuery({ ...alertsQuery, select: openOnly, enabled });
}
