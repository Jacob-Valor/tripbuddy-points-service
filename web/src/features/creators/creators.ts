import type { Tone } from "../../components/ui/pill";
import { creatorBasisValues } from "../../lib/api/generated/admin";
import { formatPoints } from "../../lib/money";
import type { CreatorBasis, CreatorTarget } from "./api";

// The contract's maximum page (`limit`, maximum: 200, the adjustments rule), newest updated first.
export const LIST_LIMIT = 200;

export type PayoutFilter = "true" | "false";
export type CreatorSearch = { basis?: CreatorBasis; payout_ready?: PayoutFilter };

// The list's URL search: anything the contract does not know is dropped, not sent.
export function parseCreatorSearch(s: Record<string, unknown>): CreatorSearch {
  const basis = creatorBasisValues.find((b) => b === s.basis);
  const ready = String(s.payout_ready);
  return {
    basis,
    payout_ready: ready === "true" || ready === "false" ? ready : undefined,
  };
}

// One tone per basis of the contract: a basis it adds fails to compile here.
export const BASIS_TONES: Record<CreatorBasis, Tone> = { founding: "ok", target: "ok", none: "neutral" };

// The numbers of the last target check, grouped for the "followers 240 / 100, views 3,150 / 1,500" line.
export function targetNumbers(t: CreatorTarget): Record<"followers" | "followersTarget" | "views" | "viewsTarget", string> {
  return {
    followers: formatPoints(t.followers),
    followersTarget: formatPoints(t.followers_target),
    views: formatPoints(t.views_30d),
    viewsTarget: formatPoints(t.views_target),
  };
}

// "2026-12-17 – 2027-12-16", both days included; null when not a Founding Creator.
export function foundingWindow(from?: string | null, until?: string | null): string | null {
  return from && until ? `${from} – ${until}` : null;
}
