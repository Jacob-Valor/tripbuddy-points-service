import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { type BanBody, backendBan } from "../../lib/api/backend-ban";
import { useAuth, useCan } from "../auth/SessionProvider";

// The backend's ban of one user, read with the staff member's backend access token. Only asked
// for by staff holding bp.ban (the backend's GET is assumed to need users.ban too).
export function useBackendBan(userId: string) {
  const { session } = useAuth();
  const mayBan = useCan("bp.ban");
  return useQuery({
    queryKey: ["backend-ban", userId],
    enabled: mayBan && !!session,
    queryFn: () => backendBan.get(session?.backendAccess ?? "", userId),
  });
}

// After a ban or unban: the backend's state at once; the points status too, which changes only when
// user.banned / user.unbanned arrives, so the screen says "points updates shortly" instead of guessing.
function useRefetch(userId: string) {
  const qc = useQueryClient();
  return () => {
    qc.invalidateQueries({ queryKey: ["backend-ban", userId] });
    qc.invalidateQueries({ queryKey: ["user-status", userId] });
  };
}

export function useBan(userId: string) {
  const { session } = useAuth();
  const refetch = useRefetch(userId);
  return useMutation({
    mutationFn: ({ body, key }: { body: BanBody; key: string }) =>
      backendBan.ban(session?.backendAccess ?? "", userId, body, key),
    onSuccess: refetch,
  });
}

export function useUnban(userId: string) {
  const { session } = useAuth();
  const refetch = useRefetch(userId);
  return useMutation({
    mutationFn: ({ reason, key }: { reason: string; key: string }) =>
      backendBan.unban(session?.backendAccess ?? "", userId, reason, key),
    onSuccess: refetch,
  });
}
