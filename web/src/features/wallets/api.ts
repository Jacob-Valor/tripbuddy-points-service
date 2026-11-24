import { useInfiniteQuery } from "@tanstack/react-query";
import type { components, paths } from "../../lib/api/generated/admin";
import { points, unwrap } from "../../lib/api/points-client";

type Page = paths["/api/v1/admin/wallets/{userID}"]["get"]["responses"]["200"]["content"]["application/json"]["data"];
export type Entry = components["schemas"]["Entry"];

// Keyset pages of 50 entries, newest first (`before` = last id of the previous page).
export function useWallet(userId: string) {
  return useInfiniteQuery({
    queryKey: ["wallet", userId],
    initialPageParam: 0,
    queryFn: ({ pageParam }) =>
      unwrap<Page>(
        points.GET("/api/v1/admin/wallets/{userID}", {
          params: { path: { userID: userId }, query: pageParam ? { before: pageParam } : {} },
        }),
      ),
    getNextPageParam: (last) => ((last?.entries?.length ?? 0) === 50 ? last?.next_before : undefined),
  });
}
