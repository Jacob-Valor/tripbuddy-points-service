import { createFileRoute } from "@tanstack/react-router";

// Only the search check loads with the first screen (patterns as SPONSOR_ID and MONTH); the page is
// statements.lazy.tsx.
export const Route = createFileRoute("/_staff/statements")({
  validateSearch: (s: Record<string, unknown>): { sponsor?: string; month?: string } => ({
    sponsor: typeof s.sponsor === "string" && /^[A-Za-z0-9_-]{1,64}$/.test(s.sponsor) ? s.sponsor : undefined,
    month: typeof s.month === "string" && /^\d{4}-(0[1-9]|1[0-2])$/.test(s.month) ? s.month : undefined,
  }),
});
