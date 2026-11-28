import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import type { components } from "../../lib/api/generated/admin";
import { points, unwrap } from "../../lib/api/points-client";

export type KillSwitch = components["schemas"]["KillSwitch"];

const key = ["kill-switches"] as const;

export function useKillSwitches({ enabled = true }: { enabled?: boolean } = {}) {
  return useQuery({
    queryKey: key,
    enabled,
    queryFn: () => unwrap<KillSwitch[]>(points.GET("/api/v1/admin/kill-switches")),
    refetchInterval: 60_000,
  });
}

export function useSetKillSwitch() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (v: { key: string; off: boolean; reason: string }) =>
      unwrap<KillSwitch>(
        points.PUT("/api/v1/admin/kill-switches/{key}", {
          params: { path: { key: v.key } },
          body: { off: v.off, reason: v.reason },
        }),
      ),
    // The screen shows the server's answer, never a guess (no optimistic update).
    onSuccess: () => qc.invalidateQueries({ queryKey: key }),
  });
}
