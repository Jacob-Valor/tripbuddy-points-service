import type { QueryClient } from "@tanstack/react-query";

// The router does not re-run route guards when its context changes, so losing the session (Sign
// out, or a renewal that failed) left staff on a page with no session and the previous person's
// data still in the cache. On that transition: forget every cached answer, then re-run the guards
// (the _staff guard sends the browser to /login).
export function afterSessionChange(
  hadSession: boolean,
  hasSession: boolean,
  { queryClient, router }: { queryClient: QueryClient; router: { invalidate: () => unknown } },
): void {
  if (!hadSession || hasSession) return;
  queryClient.clear();
  router.invalidate();
}
