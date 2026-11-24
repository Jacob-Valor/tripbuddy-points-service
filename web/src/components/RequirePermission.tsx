import type { ReactNode } from "react";
import { useCan } from "../features/auth/SessionProvider";
import type { Permission } from "../features/auth/session";

// Hides actions the token does not allow; the staff API still checks every call.
export function RequirePermission({ perm, children }: { perm: Permission; children: ReactNode }) {
  return useCan(perm) ? children : null;
}
