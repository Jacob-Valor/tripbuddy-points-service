import { queryOptions, useQuery } from "@tanstack/react-query";
import type { components } from "../../lib/api/generated/admin";
import { points, unwrap } from "../../lib/api/points-client";

export type Me = components["schemas"]["Me"];
export type Settings = components["schemas"]["Settings"];

// What the server says this token may do and the policy it enforces (spec §12): screens show the
// server's view and its numbers (approval threshold, limits, LAK rate, lock days), never their own.
export const meQuery = queryOptions({ queryKey: ["me"], queryFn: () => unwrap<Me>(points.GET("/api/v1/admin/me")) });

export function useMe() {
  return useQuery(meQuery);
}

// undefined until /me answered (and when it cannot: it needs bp.read, like every screen that quotes the policy).
export function useSettings(): Settings | undefined {
  return useQuery(meQuery).data?.settings;
}
