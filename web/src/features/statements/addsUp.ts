import type { components } from "../../lib/api/generated/admin";

export type SponsorStatement = components["schemas"]["SponsorStatement"];

// closing = opening + given + returned − redeemed − expired − taken_back. The server's numbers are
// the source; this is a check on screen, and a non-zero gap is shown as an error, never corrected.
export function statementGap(s: Omit<SponsorStatement, "sponsor_id" | "month" | "from" | "to">): number {
  return s.closing_held - (s.opening_held + s.given + s.returned - s.redeemed - s.expired - s.taken_back);
}

const VIENTIANE_MS = 7 * 3_600_000;

// The Lao month before the one `now` is in ("2026-11" on any Vientiane day of December 2026): the
// latest the server may serve.
export function previousLaoMonth(now: Date): string {
  const lao = new Date(now.getTime() + VIENTIANE_MS);
  const d = new Date(Date.UTC(lao.getUTCFullYear(), lao.getUTCMonth() - 1, 1));
  return d.toISOString().slice(0, 7);
}

export const MONTH = /^\d{4}-(0[1-9]|1[0-2])$/;
