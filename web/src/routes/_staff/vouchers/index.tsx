import { createFileRoute } from "@tanstack/react-router";
import type { RefundStatus } from "../../../features/vouchers/api";
import { adjustmentStatusValues } from "../../../lib/api/generated/admin";

// Only the search check loads with the first screen; the page is vouchers/index.lazy.tsx.
export const Route = createFileRoute("/_staff/vouchers/")({
  validateSearch: (s: Record<string, unknown>): { status?: RefundStatus | "all"; user?: string; before?: number } => ({
    status: s.status === "all" ? "all" : adjustmentStatusValues.find((x) => x === s.status),
    user: typeof s.user === "string" && s.user.trim() ? s.user.trim() : undefined,
    before: typeof s.before === "number" && Number.isSafeInteger(s.before) && s.before > 0 ? s.before : undefined,
  }),
});
