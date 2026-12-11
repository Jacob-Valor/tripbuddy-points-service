import { createFileRoute } from "@tanstack/react-router";
import { type GuaranteeSearch, parseGuaranteeSearch } from "../../features/guarantee/search";

// Only the search check loads with the first screen; the page is guarantee.lazy.tsx.
export const Route = createFileRoute("/_staff/guarantee")({
  validateSearch: (s: Record<string, unknown>): GuaranteeSearch => parseGuaranteeSearch(s),
});
