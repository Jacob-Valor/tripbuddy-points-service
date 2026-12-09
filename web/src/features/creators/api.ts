import { useQuery } from "@tanstack/react-query";
import type { components } from "../../lib/api/generated/admin";
import { points, unwrap } from "../../lib/api/points-client";
import { type CreatorSearch, LIST_LIMIT } from "./creators";

export type Creator = components["schemas"]["Creator"];
export type CreatorDetail = components["schemas"]["CreatorDetail"];
export type CreatorBasis = components["schemas"]["CreatorBasis"];
export type CreatorTarget = NonNullable<components["schemas"]["CreatorTarget"]>;

export function useCreators(search: CreatorSearch) {
  return useQuery({
    queryKey: ["creators", { basis: search.basis ?? null, payout_ready: search.payout_ready ?? null }],
    queryFn: () =>
      unwrap<Creator[]>(points.GET("/api/v1/admin/creators", { params: { query: { ...search, limit: LIST_LIMIT } } })),
  });
}

export function useCreator(userId: string) {
  return useQuery({
    queryKey: ["creator", userId],
    queryFn: () =>
      unwrap<CreatorDetail>(points.GET("/api/v1/admin/creators/{user_id}", { params: { path: { user_id: userId } } })),
  });
}
