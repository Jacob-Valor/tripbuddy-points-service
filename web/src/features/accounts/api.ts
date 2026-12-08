import { useQuery } from "@tanstack/react-query";
import type { components } from "../../lib/api/generated/admin";
import { points, unwrap } from "../../lib/api/points-client";

export type Account = components["schemas"]["Account"];
export type AccountDetail = components["schemas"]["AccountDetail"];

export function useAccounts({ enabled = true }: { enabled?: boolean } = {}) {
  return useQuery({
    queryKey: ["accounts"],
    queryFn: () => unwrap<Account[]>(points.GET("/api/v1/admin/accounts")),
    enabled,
  });
}

export function useAccount(id: string) {
  return useQuery({
    queryKey: ["account", id],
    queryFn: () => unwrap<AccountDetail>(points.GET("/api/v1/admin/accounts/{id}", { params: { path: { id } } })),
  });
}
