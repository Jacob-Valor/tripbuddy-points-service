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
const WINDOW_MS = 30 * DAY_MS;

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

export type Summary = {
  totals: Record<Bucket, number>;
  net: number;
  count: number;
  // true when every entry from the last 30 days is loaded: an older one is loaded, or none exist.
  complete: boolean;
  oldest: string | null;
};

export function summarize(entries: Entry[], now: Date, noMorePages: boolean): Summary {
  const since = now.getTime() - WINDOW_MS;
  const totals: Record<Bucket, number> = { earned: 0, spent: 0, adjusted: 0, lost: 0 };
  let count = 0;
  for (const entry of entries) {
    if (Date.parse(entry.created_at ?? "") < since) continue;
    const bucket = (Object.keys(BUCKET_TYPES) as Bucket[]).find((b) => BUCKET_TYPES[b].includes(entry.type ?? ""));
    if (!bucket) continue;
    totals[bucket] += entry.amount ?? 0;
    count++;
  }
  const oldest = entries.at(-1)?.created_at ?? null;
  return {
    totals,
    net: totals.earned + totals.spent + totals.adjusted + totals.lost,
    count,
    complete: noMorePages || (oldest !== null && Date.parse(oldest) < since),
    oldest,
  };
}
