import { createFileRoute } from "@tanstack/react-router";
import type { ReviewQueue } from "../../../features/reviews/api";
import { reviewQueueValues } from "../../../lib/api/generated/admin";

// Only the search check loads with the first screen; the page is reviews/index.lazy.tsx.
export const Route = createFileRoute("/_staff/reviews/")({
  validateSearch: (s: Record<string, unknown>): { kind?: ReviewQueue; review?: string } => ({
    kind: reviewQueueValues.find((x) => x === s.kind),
    review: typeof s.review === "string" && s.review.trim() ? s.review.trim() : undefined,
  }),
});
