import { useInfiniteQuery } from "@tanstack/react-query";
import type { components } from "../../lib/api/generated/admin";
import { points, unwrap } from "../../lib/api/points-client";

export type WalletPage = components["schemas"]["WalletPage"];
export type Entry = components["schemas"]["Entry"];
export type EntryType = components["schemas"]["EntryType"];
export type EntryCategory = components["schemas"]["EntryCategory"];

// Keyset pages, newest first: `before` is the last id of the previous page, and the server sends
// `next_before` only while older entries exist.
export function useWallet(userId: string) {
  return useInfiniteQuery({
    queryKey: ["wallet", userId],
    initialPageParam: 0,
    queryFn: ({ pageParam }) =>
      unwrap<WalletPage>(
        points.GET("/api/v1/admin/wallets/{userID}", {
          params: { path: { userID: userId }, query: pageParam ? { before: pageParam } : {} },
        }),
      ),
    getNextPageParam: (last) => last.next_before,
  });
}
