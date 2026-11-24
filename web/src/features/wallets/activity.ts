import { entryTypeValues } from "../../lib/api/generated/admin";
import { DAY_MS, laoDay } from "../../lib/dates";
import type { Entry, EntryType } from "./api";

// The wallet page reads like a statement: entries grouped by Vientiane day, and a 30-day summary in
// four buckets. Amounts are signed in the ledger, so a bucket is a plain sum (refunds net against
// spending).
export type Bucket = "earned" | "spent" | "adjusted" | "lost";

// Every ledger entry type (the contract's enum) is in exactly one bucket: a type the contract adds
// fails to compile here, instead of vanishing from the chart (which would then not sum to the balance).
const BUCKET_OF: Record<EntryType, Bucket> = {
  earn: "earned",
  spend: "spent",
  refund: "spent",
  admin: "adjusted",
  expiry: "lost",
  take_back: "lost",
};

export const BUCKETS: readonly Bucket[] = ["earned", "spent", "adjusted", "lost"];

export const BUCKET_TYPES: Record<Bucket, readonly EntryType[]> = {
  earned: entryTypeValues.filter((t) => BUCKET_OF[t] === "earned"),
  spent: entryTypeValues.filter((t) => BUCKET_OF[t] === "spent"),
  adjusted: entryTypeValues.filter((t) => BUCKET_OF[t] === "adjusted"),
  lost: entryTypeValues.filter((t) => BUCKET_OF[t] === "lost"),
};

export const bucketOf = (type: EntryType): Bucket => BUCKET_OF[type];

// The entries one filter button or chart bar selects ("all" selects every one).
export function inBucket(entries: Entry[], filter: Bucket | "all"): Entry[] {
  return filter === "all" ? entries : entries.filter((e) => BUCKET_OF[e.type] === filter);
}

export type DayGroup = { day: string; kind: "today" | "yesterday" | "date"; net: number; entries: Entry[] };

// Entries arrive newest first; groups keep that order.
export function groupByDay(entries: Entry[], now: Date): DayGroup[] {
  const today = laoDay(now);
  const yesterday = laoDay(now.getTime() - DAY_MS);
  const groups: DayGroup[] = [];
  for (const entry of entries) {
    const day = laoDay(entry.created_at);
    let g = groups.at(-1);
    if (g?.day !== day) {
      g = { day, kind: day === today ? "today" : day === yesterday ? "yesterday" : "date", net: 0, entries: [] };
      groups.push(g);
    }
    g.entries.push(entry);
    g.net += entry.amount;
  }
  return groups;
}
