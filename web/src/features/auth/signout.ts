import type { QueryClient } from "@tanstack/react-query";

// The router does not re-run route guards when its context changes, so losing the session (Sign
// out, or a renewal that failed) left staff on a page with no session and the previous person's
// data still in the cache. On that transition: forget every cached answer, and whatever else the
// app keeps about this person in the browser (`forget`, supplied by the app: the wallets they looked
// up, for shared machines), then re-run the guards (the _staff guard sends the browser to /login).
// Preferences such as theme stay.
export function afterSessionChange(
  hadSession: boolean,
  hasSession: boolean,
  { queryClient, router, forget }: { queryClient: QueryClient; router: { invalidate: () => unknown }; forget: () => void },
): void {
  if (!hadSession || hasSession) return;
  queryClient.clear();
  forget();
  router.invalidate();
}
