import { createFileRoute } from "@tanstack/react-router";
import type { CampaignStatus } from "../../../features/campaigns/api";
import { campaignStatusValues } from "../../../lib/api/generated/admin";

// Only the search check loads with the first screen; the page is campaigns/index.lazy.tsx.
export const Route = createFileRoute("/_staff/campaigns/")({
  validateSearch: (s: Record<string, unknown>): { status?: CampaignStatus } => ({
    status: campaignStatusValues.find((x) => x === s.status),
  }),
});
