import { createFileRoute } from "@tanstack/react-router";
import { isMonday } from "../../features/farming/farming";

// Only the search check loads with the first screen; the page is farming.lazy.tsx.
export const Route = createFileRoute("/_staff/farming")({
  validateSearch: (s: Record<string, unknown>): { week?: string } => ({
    week: typeof s.week === "string" && isMonday(s.week) ? s.week : undefined,
  }),
});
