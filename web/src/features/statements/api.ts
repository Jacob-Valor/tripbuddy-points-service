import { useQuery } from "@tanstack/react-query";
import { points, unwrap } from "../../lib/api/points-client";
import type { SponsorStatement } from "./addsUp";

export function useStatement(sponsor: string | undefined, month: string | undefined) {
  return useQuery({
    queryKey: ["statement", sponsor ?? null, month ?? null],
    queryFn: () =>
      unwrap<SponsorStatement>(
        points.GET("/api/v1/admin/sponsors/{id}/statement", {
          params: { path: { id: sponsor ?? "" }, query: { month: month ?? "" } },
        }),
      ),
    enabled: !!sponsor && !!month,
  });
}
