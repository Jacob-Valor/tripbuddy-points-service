import type { Entry } from "./api";

// The wallet page reads like a statement: entries grouped by Vientiane day, and a 30-day summary in
// four buckets. Amounts are signed in the ledger, so a bucket is a plain sum (refunds net against
// spending).
export type Bucket = "earned" | "spent" | "adjusted" | "lost";

export const BUCKET_TYPES: Record<Bucket, readonly string[]> = {
  earned: ["earn"],
  spent: ["spend", "refund"],
  adjusted: ["admin"],
  lost: ["expiry", "take_back"],
};

const VIENTIANE_MS = 7 * 3600_000; // UTC+7, no daylight saving
const DAY_MS = 86_400_000;

export function laoDay(iso: string): string {
  return new Date(Date.parse(iso) + VIENTIANE_MS).toISOString().slice(0, 10);
}

export type DayGroup = { day: string; kind: "today" | "yesterday" | "date"; net: number; entries: Entry[] };

// Entries arrive newest first; groups keep that order.
export function groupByDay(entries: Entry[], now: Date): DayGroup[] {
  const today = laoDay(now.toISOString());
  const yesterday = laoDay(new Date(now.getTime() - DAY_MS).toISOString());
  const groups: DayGroup[] = [];
  for (const entry of entries) {
    const day = laoDay(entry.created_at ?? "");
    let g = groups.at(-1);
    if (g?.day !== day) {
      g = { day, kind: day === today ? "today" : day === yesterday ? "yesterday" : "date", net: 0, entries: [] };
      groups.push(g);
    }
    g.entries.push(entry);
    g.net += entry.amount ?? 0;
  }
  return groups;
}
