import { describe, expect, test } from "bun:test";
import type { Entry } from "./api";
import { balancesAfter, needsMorePages, sources, unlockSchedule, waterfall, windowOf } from "./statement";

let id = 1000;
// The server locks earnings: spendable_after = created_at + its lock days (7 by default).
const e = (type: string, amount: number, created_at: string, category?: string, lockDays = type === "earn" ? 7 : 0): Entry =>
  ({
    id: id--,
    type,
    amount,
    created_at,
    category,
    spendable_after: lockDays ? new Date(Date.parse(created_at) + lockDays * 86_400_000).toISOString() : undefined,
    user_id: "u_1",
    source_type: "s",
    source_id: "1",
  }) as Entry;
// 24 Nov 2026 13:00 in Vientiane; 30 days back is 25 Oct 06:00 UTC.
const now = new Date("2026-11-24T06:00:00Z");

describe("needsMorePages", () => {
  const recent = [e("earn", 50, "2026-11-20T00:00:00Z")];
  test("keeps loading while the loaded entries do not reach 30 days back", () => {
    expect(needsMorePages(recent, now, true)).toBe(true);
  });
  test("stops once an entry older than 30 days is loaded, or there is nothing more", () => {
    expect(needsMorePages([...recent, e("earn", 50, "2026-10-01T00:00:00Z")], now, true)).toBe(false);
    expect(needsMorePages(recent, now, false)).toBe(false);
  });
  test("stops at the cap, however recent the entries are", () => {
    const many = Array.from({ length: 200 }, () => e("earn", 5, "2026-11-23T00:00:00Z"));
    expect(needsMorePages(many, now, true)).toBe(false);
  });
});

describe("windowOf", () => {
  test("is the last 30 days when they are all loaded", () => {
    expect(windowOf([e("earn", 5, "2026-10-01T00:00:00Z")], now, true)).toEqual({
      from: "2026-10-25T06:00:00.000Z",
      capped: false,
    });
    expect(windowOf([e("earn", 5, "2026-11-20T00:00:00Z")], now, false)).toEqual({
      from: "2026-10-25T06:00:00.000Z",
      capped: false,
    });
  });
  test("when the cap stopped loading inside the 30 days, it starts at the oldest loaded entry", () => {
    const list = [e("earn", 5, "2026-11-23T00:00:00Z"), e("earn", 5, "2026-11-20T19:15:00Z")];
    expect(windowOf(list, now, true)).toEqual({ from: "2026-11-20T19:15:00Z", capped: true });
  });
});

describe("waterfall", () => {
  const list = [
    e("earn", 250, "2026-11-24T05:00:00Z"),
    e("spend", -1500, "2026-11-23T11:44:00Z"),
    e("admin", 2000, "2026-11-22T02:29:00Z"),
    e("refund", 500, "2026-11-16T07:20:00Z"),
    e("expiry", -300, "2026-11-19T17:05:00Z"),
    e("earn", 999, "2026-10-01T00:00:00Z"), // before the window
  ];
  const w = waterfall(list, 12_400, { from: "2026-10-25T06:00:00.000Z", capped: false });

  test("adds each bucket inside the window; refunds net into Spent", () => {
    expect(w.totals).toEqual({ earned: 250, spent: -1000, adjusted: 2000, lost: -300 });
    expect(w.refunds).toBe(500);
    expect(w.count).toBe(5);
  });

  test("the start is today's balance minus everything since, so start plus the bars is today", () => {
    expect(w.net).toBe(950);
    expect(w.start).toBe(11_450);
  });
});

describe("sources", () => {
  test("ranks points in by source, top three and Other; refunds are not a source", () => {
    const list = [
      e("earn", 2800, "2026-11-20T00:00:00Z", "play"),
      e("admin", 2000, "2026-11-20T00:00:00Z"),
      e("earn", 1250, "2026-11-20T00:00:00Z", "daily"),
      e("earn", 200, "2026-11-20T00:00:00Z", "visit"),
      e("earn", 100, "2026-11-20T00:00:00Z", "mission"),
      e("refund", 500, "2026-11-20T00:00:00Z"),
      e("admin", -400, "2026-11-20T00:00:00Z"),
    ];
    const s = sources(list);
    expect(s.parts).toEqual([
      { key: "play", points: 2800 },
      { key: "admin", points: 2000 },
      { key: "daily", points: 1250 },
      { key: "other", points: 300 },
    ]);
    expect(s).toMatchObject({ total: 6350, earned: 4350, staff: 2000 });
  });
});

describe("unlockSchedule", () => {
  test("lists earnings still inside their 7-day lock by the Vientiane day they unlock", () => {
    const list = [
      e("earn", 50, "2026-11-24T01:00:00Z"),
      e("earn", 200, "2026-11-23T20:00:00Z"), // 24 Nov 03:00 Vientiane: unlocks 1 Dec
      e("admin", 2000, "2026-11-22T00:00:00Z"), // staff adjustments do not lock
      e("earn", 250, "2026-11-18T00:00:00Z"),
      e("earn", 999, "2026-11-10T00:00:00Z"), // already unlocked
    ];
    const s = unlockSchedule(list, now, 500);
    expect(s.days).toEqual([
      { day: "2026-11-25", points: 250 },
      { day: "2026-12-01", points: 250 },
    ]);
    expect(s).toMatchObject({ listed: 500, short: false });
  });

  test("says when the loaded earnings fall short of the server's locked total", () => {
    expect(unlockSchedule([e("earn", 50, "2026-11-24T01:00:00Z")], now, 950)).toMatchObject({ listed: 50, short: true });
  });

  test("listing more than the server's locked total is not 'short' (the server is the truth)", () => {
    expect(unlockSchedule([e("earn", 500, "2026-11-24T01:00:00Z")], now, 300)).toMatchObject({ short: false });
  });

  test("reads each entry's own unlock time, whatever the lock period is", () => {
    const s = unlockSchedule([e("earn", 40, "2026-11-24T01:00:00Z", undefined, 3)], now, 40);
    expect(s.days).toEqual([{ day: "2026-11-27", points: 40 }]);
  });
});

describe("balancesAfter", () => {
  test("walks back from today's balance: after each entry, and at the end of each day", () => {
    const a = e("earn", 250, "2026-11-24T05:00:00Z");
    const b = e("spend", -1500, "2026-11-23T11:44:00Z");
    const c = e("earn", 200, "2026-11-23T02:15:00Z");
    const r = balancesAfter([a, b, c], 12_400);
    expect([a, b, c].map((x) => r.after.get(x.id ?? 0))).toEqual([12_400, 12_150, 13_650]);
    expect(r.dayEnd).toEqual({ "2026-11-24": 12_400, "2026-11-23": 12_150 });
  });
});
