import { useQuery } from "@tanstack/react-query";
import type { components } from "../../lib/api/generated/admin";
import { points, unwrap } from "../../lib/api/points-client";

export type CreatorCashClose = components["schemas"]["CreatorCashClose"];
export type CreatorCashCloseDetail = components["schemas"]["CreatorCashCloseDetail"];
export type CreatorCashLine = components["schemas"]["CreatorCashLine"];
export type CreatorCashCreator = components["schemas"]["CreatorCashCreator"];
export type CreatorCashDay = components["schemas"]["CreatorCashDay"];
export type CreatorCashHold = components["schemas"]["CreatorCashHold"];

// Intent 0042 req. 20: closes and holds need bp.report, one creator's month bp.read.
export function useCreatorCashCloses() {
  return useQuery({
    queryKey: ["creator-cash", "closes"],
    queryFn: () => unwrap<CreatorCashClose[]>(points.GET("/api/v1/admin/creator-cash/closes")),
  });
}

export function useCreatorCashClose(month: string) {
  return useQuery({
    queryKey: ["creator-cash", "close", month],
    queryFn: () =>
      unwrap<CreatorCashCloseDetail>(points.GET("/api/v1/admin/creator-cash/closes/{month}", { params: { path: { month } } })),
  });
}

export function useOpenHolds() {
  return useQuery({
    queryKey: ["creator-cash", "holds", "open"],
    queryFn: () =>
      unwrap<CreatorCashHold[]>(points.GET("/api/v1/admin/creator-cash/holds", { params: { query: { state: "open" } } })),
  });
}

export function useCreatorCash(userId: string, month: string) {
  return useQuery({
    queryKey: ["creator-cash", "creator", userId, month],
    queryFn: () =>
      unwrap<CreatorCashCreator>(
        points.GET("/api/v1/admin/creator-cash/creators/{user_id}", { params: { path: { user_id: userId }, query: { month } } }),
      ),
  });
}
