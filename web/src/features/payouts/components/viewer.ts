import { useAuth } from "../../auth/SessionProvider";
import { can } from "../../auth/session";
import type { Viewer } from "../payouts";

export function useViewer(): Viewer {
  const { session } = useAuth();
  return { subject: session?.subject ?? "", can: (p) => can(session, p) };
}
