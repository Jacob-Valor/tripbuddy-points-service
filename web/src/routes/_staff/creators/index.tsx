import { createFileRoute } from "@tanstack/react-router";
import { type CreatorSearch, parseCreatorSearch } from "../../../features/creators/creators";

// Only the search check loads with the first screen; the page is creators/index.lazy.tsx.
export const Route = createFileRoute("/_staff/creators/")({
  validateSearch: (s: Record<string, unknown>): CreatorSearch => parseCreatorSearch(s),
});
