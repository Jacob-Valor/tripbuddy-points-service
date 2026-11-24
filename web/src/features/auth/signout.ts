import type { QueryClient } from "@tanstack/react-query";
import { RECENT_KEY } from "../wallets/filter";

// The router does not re-run route guards when its context changes, so losing the session (Sign
// out, or a renewal that failed) left staff on a page with no session and the previous person's
// data still in the cache. On that transition: forget every cached answer and the wallets this
// person looked up (shared machines), then re-run the guards (the _staff guard sends the browser
// to /login). Preferences such as theme stay.
export function afterSessionChange(
  hadSession: boolean,
  hasSession: boolean,
  {
    queryClient,
    router,
    storage,
  }: { queryClient: QueryClient; router: { invalidate: () => unknown }; storage: Pick<Storage, "removeItem"> },
): void {
  if (!hadSession || hasSession) return;
  queryClient.clear();
  storage.removeItem(RECENT_KEY);
  router.invalidate();
}
