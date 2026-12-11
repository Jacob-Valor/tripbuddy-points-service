import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { type BanBody, backendBan } from "../../lib/api/backend-ban";
import { useAuth, useCan } from "../auth/SessionProvider";

// The backend's ban of one user, read with the staff member's backend access token. Only asked
// for by staff holding bp.ban (the backend's GET, too, is for its super-admin role only).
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
// A refusal re-reads as well (ALREADY_BANNED, NOT_BANNED: someone else changed the ban meanwhile);
// the dialogs live outside the re-read part of the panel, so the refusal stays on screen.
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
    onSettled: refetch,
  });
}

export function useUnban(userId: string) {
  const { session } = useAuth();
  const refetch = useRefetch(userId);
  return useMutation({
    mutationFn: ({ reason, key }: { reason: string; key: string }) =>
      backendBan.unban(session?.backendAccess ?? "", userId, reason, key),
    onSettled: refetch,
  });
}
