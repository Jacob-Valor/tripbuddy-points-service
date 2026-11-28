import { describe, expect, test } from "bun:test";
import { entryTypeValues } from "../../lib/api/generated/admin";
import { BUCKET_TYPES, groupByDay, inBucket } from "./activity";
import type { Entry } from "./api";

const e = (id: number, type: string, amount: number, created_at: string): Entry =>
  ({ id, type, amount, created_at, user_id: "u_1", reason: "r", rule_key: `k${id}`, source_type: "s", source_id: "1" }) as Entry;
// 24 Nov 2026 13:00 in Vientiane.
const now = new Date("2026-11-24T06:00:00Z");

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

describe("BUCKET_TYPES", () => {
  test("every ledger type of the contract falls in exactly one bucket", () => {
    const all = Object.values(BUCKET_TYPES).flat().sort();
    expect(all).toEqual([...entryTypeValues].sort());
  });
});

describe("inBucket", () => {
  const entries = [
    e(1, "earn", 10, "2026-11-24T05:00:00Z"),
    e(2, "spend", -5, "2026-11-24T05:00:00Z"),
    e(3, "refund", 5, "2026-11-24T05:00:00Z"),
  ];

  test("all keeps every entry", () => {
    expect(inBucket(entries, "all").map((x) => x.id)).toEqual([1, 2, 3]);
  });

  test("a bucket keeps its types, in order (refunds count as spent)", () => {
    expect(inBucket(entries, "spent").map((x) => x.id)).toEqual([2, 3]);
    expect(inBucket(entries, "earned").map((x) => x.id)).toEqual([1]);
  });
});
