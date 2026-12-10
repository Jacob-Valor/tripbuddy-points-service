import { createFileRoute } from "@tanstack/react-router";
import { VENDOR_ID } from "../../../features/vouchers/rewards";

// Only the search check loads with the first screen; the page is rewards/index.lazy.tsx.
export const Route = createFileRoute("/_staff/rewards/")({
  validateSearch: (s: Record<string, unknown>): { vendor?: string; after?: string } => ({
    vendor: typeof s.vendor === "string" && VENDOR_ID.test(s.vendor) ? s.vendor : undefined,
    after: typeof s.after === "string" && s.after.length > 0 && s.after.length <= 128 ? s.after : undefined,
  }),
});
