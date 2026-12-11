import { MONTH } from "../statements/addsUp";

// The month in the address bar (/guarantee?month=2027-01); without one the page shows the
// previous Lao month, the one cmd/guarantee computes on the 15th.
export type GuaranteeSearch = { month?: string };

export function parseGuaranteeSearch(s: Record<string, unknown>): GuaranteeSearch {
  return typeof s.month === "string" && MONTH.test(s.month) ? { month: s.month } : {};
}
