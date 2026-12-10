import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { ApiError } from "../../lib/api/errors";
import { points, unwrap } from "../../lib/api/points-client";
import type { Line, Month, Summary } from "./guarantee";

// null: cmd/guarantee wrote no line for the month (404 NOT_FOUND), which the page says in its own
// words; any other refusal or outage goes to QueryState.
export function useGuaranteeMonth(month: string) {
  return useQuery({
    queryKey: ["guarantee-month", month],
    queryFn: async (): Promise<Month | null> => {
      try {
        return await unwrap<Month>(points.GET("/api/v1/admin/guarantee/{month}", { params: { path: { month } } }));
      } catch (e) {
        if (e instanceof ApiError && e.status === 404 && e.code === "NOT_FOUND") return null;
        throw e;
      }
    },
  });
}

export function useGuaranteeSummary() {
  return useQuery({
    queryKey: ["guarantee-summary"],
    queryFn: () => unwrap<Summary>(points.GET("/api/v1/admin/guarantee/creators")),
  });
}

// After any decision or refusal the month and the summary are read again: the screen never shows a
// line or a total the server did not answer.
function useRefresh() {
  const qc = useQueryClient();
  return () => Promise.all(["guarantee-month", "guarantee-summary"].map((k) => qc.invalidateQueries({ queryKey: [k] })));
}

export type LineRef = { month: string; user: string };

export function useApproveLine() {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: (v: LineRef) =>
      unwrap<Line>(
        points.POST("/api/v1/admin/guarantee/{month}/lines/{user_id}/approve", {
          params: { path: { month: v.month, user_id: v.user } },
        }),
      ),
    onSettled: () => refresh(),
  });
}

export function useExcludeLine() {
  const refresh = useRefresh();
  return useMutation({
    mutationFn: (v: LineRef & { reason: string }) =>
      unwrap<Line>(
        points.POST("/api/v1/admin/guarantee/{month}/lines/{user_id}/exclude", {
          params: { path: { month: v.month, user_id: v.user } },
          body: { reason: v.reason },
        }),
      ),
    onSettled: () => refresh(),
  });
}
