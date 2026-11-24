import type { ReactNode } from "react";
import { useAuth } from "../features/auth/SessionProvider";
import { can, type Permission } from "../features/auth/session";

// Hides actions the token does not allow; the staff API still checks every call.
export function RequirePermission({ perm, children }: { perm: Permission; children: ReactNode }) {
  const { session } = useAuth();
  return can(session, perm) ? children : null;
}
