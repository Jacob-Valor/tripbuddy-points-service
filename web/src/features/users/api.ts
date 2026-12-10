import { useQuery } from "@tanstack/react-query";
import { ApiError } from "../../lib/api/errors";
import type { components } from "../../lib/api/generated/admin";
import { points, unwrap } from "../../lib/api/points-client";

export type UserStatus = components["schemas"]["UserStatus"];

// null: points holds no record of this user (404 NOT_FOUND), which the screen says in its own
// words; any other refusal or outage goes to QueryState.
export function useUserStatus(userId: string) {
  return useQuery({
    queryKey: ["user-status", userId],
    queryFn: async (): Promise<UserStatus | null> => {
      try {
        return await unwrap<UserStatus>(
          points.GET("/api/v1/admin/users/{userID}/status", { params: { path: { userID: userId } } }),
        );
      } catch (e) {
        if (e instanceof ApiError && e.status === 404 && e.code === "NOT_FOUND") return null;
        throw e;
      }
    },
  });
}
