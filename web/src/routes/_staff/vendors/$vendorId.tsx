import { createFileRoute } from "@tanstack/react-router";

// Only the search check loads with the first screen; the page is $vendorId.lazy.tsx.
export const Route = createFileRoute("/_staff/vendors/$vendorId")({
  validateSearch: (s: Record<string, unknown>): { month?: string } => ({
    month: typeof s.month === "string" && /^\d{4}-(0[1-9]|1[0-2])$/.test(s.month) ? s.month : undefined,
  }),
});
