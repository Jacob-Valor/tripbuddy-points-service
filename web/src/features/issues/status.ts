import type { Tone } from "../../components/ui/pill";
import type { Issue, IssueStatus } from "./api";

export const ISSUE_TONES: Record<IssueStatus, Tone> = {
  pending: "warn",
  approved: "ok",
  rejected: "bad",
  expired: "neutral",
  withdrawn: "neutral",
};

// The server's maximum page; also the largest count shown as a number.
export const ISSUE_LIST_LIMIT = 200;

// The instant a pending request stops being decidable: hours after created_at (the issue log's
// 72 h, the same as the adjustments' settings.approval_expiry_hours).
export function issueExpiresAt(i: Pick<Issue, "created_at">, hours: number): string {
  return new Date(Date.parse(i.created_at) + hours * 3_600_000).toISOString();
}

export function issuesQuery(status: IssueStatus | undefined, accountId?: string) {
  const account = accountId?.trim() || null;
  return {
    queryKey: ["issues", { status: status ?? null, account }] as const,
    params: { ...(status && { status }), ...(account && { account_id: account }), limit: ISSUE_LIST_LIMIT },
  };
}
