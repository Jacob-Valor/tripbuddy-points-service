import { useQuery } from "@tanstack/react-query";
import { points, unwrap } from "../../lib/api/points-client";
import type { FarmingReport } from "./farming";

// useFarming reads the weekly farming report (Spec D.8) for a Monday; undefined: the server's latest.
export function useFarming(week: string | undefined) {
  return useQuery({
    queryKey: ["farming", week ?? null],
    queryFn: () =>
      unwrap<FarmingReport>(points.GET("/api/v1/admin/reports/farming", { params: { query: week ? { week } : {} } })),
  });
}
