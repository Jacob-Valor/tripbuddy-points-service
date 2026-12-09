import type { UserStatus } from "./api";

// What stops this user, as points last heard it. Each block names whether it stops earning,
// spending or both (ledger EarnRefusal / SpendRefusal order). Only facts the server sent: an
// unknown age is listed as "maybe", since refusing it is cmd/api's EARN_AGE_UNKNOWN setting.
export type Block = "banned" | "notEligible" | "deletionPending" | "under13" | "ageUnknown" | "testGroup";
export type Stops = "earnAndSpend" | "earn" | "maybe";

export const STOPS: Record<Block, Stops> = {
  banned: "earnAndSpend",
  notEligible: "earnAndSpend",
  deletionPending: "earnAndSpend",
  under13: "earnAndSpend",
  ageUnknown: "maybe",
  testGroup: "earn",
};

export function blocks(s: UserStatus): Block[] {
  const out: Block[] = [];
  if (s.ban?.banned) out.push("banned");
  if (s.earn_eligibility && !s.earn_eligibility.can_earn) out.push("notEligible");
  if (s.deletion?.pending) out.push("deletionPending");
  if (s.age?.known === true && s.age.is_13_plus === false) out.push("under13");
  if (s.age === null || s.age.known === false) out.push("ageUnknown");
  if (s.test_group?.withheld_now) out.push("testGroup");
  return out;
}

// Days from the Lao date to a due instant, rounded up (0 when due or past): "forfeit in N days".
export function daysUntil(dueIso: string, nowIso: string): number {
  return Math.max(0, Math.ceil((Date.parse(dueIso) - Date.parse(nowIso)) / 86_400_000));
}
