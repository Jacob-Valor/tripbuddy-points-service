import { createFileRoute } from "@tanstack/react-router";
import type { IssueStatus } from "../../../features/issues/api";
import { issueStatusValues } from "../../../lib/api/generated/admin";

// Only the search check loads with the first screen; the page is issues/index.lazy.tsx.
export const Route = createFileRoute("/_staff/issues/")({
  validateSearch: (s: Record<string, unknown>): { status?: IssueStatus | "all"; account?: string } => ({
    status: s.status === "all" ? "all" : issueStatusValues.find((x) => x === s.status),
    account: typeof s.account === "string" && s.account.trim() ? s.account.trim() : undefined,
  }),
});
