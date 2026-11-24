import { describe, expect, test } from "bun:test";
import { BUCKET_TYPES, groupByDay, laoDay, summarize } from "./activity";
import type { Entry } from "./api";

const e = (id: number, type: string, amount: number, created_at: string): Entry =>
  ({ id, type, amount, created_at, user_id: "u_1", reason: "r", rule_key: `k${id}`, source_type: "s", source_id: "1" }) as Entry;
// 24 Nov 2026 13:00 in Vientiane.
const now = new Date("2026-11-24T06:00:00Z");

describe("laoDay", () => {
  test("is the calendar day in Vientiane (UTC+7), not in UTC", () => {
    expect(laoDay("2026-11-24T16:59:59Z")).toBe("2026-11-24");
    expect(laoDay("2026-11-24T17:00:00Z")).toBe("2026-11-25");
  });
});

describe("groupByDay", () => {
  test("groups newest first into today, yesterday and older days, each with its net", () => {
    const groups = groupByDay(
      [
        e(5, "earn", 50, "2026-11-24T05:00:00Z"),
        e(4, "earn", 200, "2026-11-23T20:00:00Z"), // 24 Nov 03:00 in Vientiane: today, not yesterday
        e(3, "spend", -1500, "2026-11-23T11:44:00Z"),
        e(2, "earn", 200, "2026-11-23T02:15:00Z"),
        e(1, "admin", 2000, "2026-11-21T02:29:00Z"),
      ],
      now,
    );
    expect(groups.map((g) => [g.day, g.kind, g.net, g.entries.map((x) => x.id)])).toEqual([
      ["2026-11-24", "today", 250, [5, 4]],
      ["2026-11-23", "yesterday", -1300, [3, 2]],
      ["2026-11-21", "date", 2000, [1]],
    ]);
  });

  test("no entries, no groups", () => {
    expect(groupByDay([], now)).toEqual([]);
  });
});

describe("summarize", () => {
  const entries = [
    e(6, "earn", 250, "2026-11-24T05:00:00Z"),
    e(5, "refund", 500, "2026-11-22T05:00:00Z"),
    e(4, "spend", -1500, "2026-11-20T05:00:00Z"),
    e(3, "admin", 2000, "2026-11-10T05:00:00Z"),
    e(2, "expiry", -300, "2026-11-01T05:00:00Z"),
    e(1, "earn", 999, "2026-10-01T05:00:00Z"), // more than 30 days ago: outside the window
  ];

  test("sums each bucket over the last 30 days; refunds net against spending", () => {
    const s = summarize(entries, now, false);
    expect(s.totals).toEqual({ earned: 250, spent: -1000, adjusted: 2000, lost: -300 });
    expect(s.net).toBe(950);
    expect(s.count).toBe(5);
  });

  test("covers the whole window once an older entry is loaded", () => {
    expect(summarize(entries, now, false).complete).toBe(true);
  });

  test("covers the whole window when there is nothing older to load", () => {
    expect(summarize(entries.slice(0, 3), now, true).complete).toBe(true);
  });

  test("says it is partial when more pages could still hold entries from the window", () => {
    const s = summarize(entries.slice(0, 3), now, false);
    expect(s.complete).toBe(false);
    expect(s.oldest).toBe("2026-11-20T05:00:00Z");
  });

  test("every ledger type falls in exactly one bucket", () => {
    const all = Object.values(BUCKET_TYPES).flat().sort();
    expect(all).toEqual(["admin", "earn", "expiry", "refund", "spend", "take_back"]);
  });
});
