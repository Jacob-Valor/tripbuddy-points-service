import { BUCKET_TYPES, type Bucket, laoDay } from "./activity";
import type { Entry } from "./api";

// The wallet page's numbers, all from the loaded ledger entries (newest first) and the server's
// balance and locked total. Amounts are signed, so every sum here is a plain sum.

const DAY_MS = 86_400_000;
const WINDOW_MS = 30 * DAY_MS;
const LOCK_MS = 7 * DAY_MS; // earnings unlock 7 days after they are earned
// The page loads pages of 50 until it reaches 30 days back, but never more than this many entries.
export const MAX_ENTRIES = 200;

const at = (x: Entry) => Date.parse(x.created_at ?? "");

export function needsMorePages(entries: Entry[], now: Date, hasNextPage: boolean): boolean {
  if (!hasNextPage || entries.length >= MAX_ENTRIES) return false;
  const oldest = entries.at(-1);
  return !oldest || at(oldest) >= now.getTime() - WINDOW_MS;
}

// The period the chart covers: the last 30 days, or, when the cap stopped loading inside them,
// from the oldest loaded entry (named to the minute on the page).
export type Window = { from: string; capped: boolean };

export function windowOf(entries: Entry[], now: Date, hasNextPage: boolean): Window {
  const thirty = new Date(now.getTime() - WINDOW_MS).toISOString();
  const oldest = entries.at(-1);
  if (!hasNextPage || !oldest || at(oldest) < now.getTime() - WINDOW_MS) return { from: thirty, capped: false };
  return { from: oldest.created_at ?? thirty, capped: true };
}

export type Waterfall = { start: number; totals: Record<Bucket, number>; net: number; refunds: number; count: number };

// Start balance → the four buckets → today's balance. The start is worked out (today's balance
// minus everything since), not stored, so start plus the bars is today's balance by construction.
export function waterfall(entries: Entry[], balance: number, w: Window): Waterfall {
  const from = Date.parse(w.from);
  const inside = entries.filter((x) => at(x) >= from);
  const totals: Record<Bucket, number> = { earned: 0, spent: 0, adjusted: 0, lost: 0 };
  let refunds = 0;
  let count = 0;
  for (const x of inside) {
    const bucket = (Object.keys(BUCKET_TYPES) as Bucket[]).find((b) => BUCKET_TYPES[b].includes(x.type ?? ""));
    if (!bucket) continue;
    totals[bucket] += x.amount ?? 0;
    if (x.type === "refund") refunds += x.amount ?? 0;
    count++;
  }
  const net = totals.earned + totals.spent + totals.adjusted + totals.lost;
  return { start: balance - net, totals, net, refunds, count };
}

// Where the points in came from: earnings by category and staff adjustments that added points.
// Refunds are not a source (they reverse spending), and deductions are not points in.
export type Sources = { parts: { key: string; points: number }[]; total: number; earned: number; staff: number };

export function sources(entries: Entry[]): Sources {
  const by = new Map<string, number>();
  let earned = 0;
  let staff = 0;
  for (const x of entries) {
    const n = x.amount ?? 0;
    if (n <= 0 || (x.type !== "earn" && x.type !== "admin")) continue;
    const key = x.type === "admin" ? "admin" : x.category || "other";
    by.set(key, (by.get(key) ?? 0) + n);
    if (x.type === "earn") earned += n;
    else staff += n;
  }
  let parts = [...by].map(([key, points]) => ({ key, points })).sort((a, b) => b.points - a.points);
  if (parts.length > 4) {
    parts = [...parts.slice(0, 3), { key: "other", points: parts.slice(3).reduce((s, p) => s + p.points, 0) }];
  }
  return { parts, total: earned + staff, earned, staff };
}

// Earnings still inside their lock, by the Vientiane day they unlock. The server's locked total is
// the truth; when the loaded earnings add up to less, the list is short and says so.
export type Unlocks = { days: { day: string; points: number }[]; listed: number; short: boolean };

export function unlockSchedule(entries: Entry[], now: Date, locked: number): Unlocks {
  const by = new Map<string, number>();
  for (const x of entries) {
    if (x.type !== "earn" || at(x) + LOCK_MS <= now.getTime()) continue;
    const day = laoDay(new Date(at(x) + LOCK_MS).toISOString());
    by.set(day, (by.get(day) ?? 0) + (x.amount ?? 0));
  }
  const days = [...by].map(([day, points]) => ({ day, points })).sort((a, b) => a.day.localeCompare(b.day));
  const listed = days.reduce((s, d) => s + d.points, 0);
  return { days, listed, short: listed < locked };
}

// The balance right after each entry, and at the end of each day, walked back from today's.
export function balancesAfter(entries: Entry[], balance: number): { after: Map<number, number>; dayEnd: Record<string, number> } {
  const after = new Map<number, number>();
  const dayEnd: Record<string, number> = {};
  let run = balance;
  for (const x of entries) {
    after.set(x.id ?? 0, run);
    dayEnd[laoDay(x.created_at ?? "")] ??= run;
    run -= x.amount ?? 0;
  }
  return { after, dayEnd };
}
