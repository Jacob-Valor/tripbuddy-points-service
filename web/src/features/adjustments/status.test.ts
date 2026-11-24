import { describe, expect, test } from "bun:test";
import type { Adjustment } from "./api";
import { countByStatus, filterAdjustments } from "./status";

const adj = (id: string, status: Adjustment["status"], user_id: string, reason: string): Adjustment => ({
  id,
  status,
  user_id,
  reason,
  amount: 100,
  needs_approval: false,
  requested_at: "2026-11-24T02:00:00Z",
  requested_by: "staff-a",
});
const list = [
  adj("1", "pending", "u_alice", "Lost voucher"),
  adj("2", "approved", "u_bob", "smoke prize"),
  adj("3", "approved", "u_carol", "Event PRIZE"),
  adj("4", "rejected", "u_dave", "duplicate"),
];

describe("countByStatus", () => {
  test("counts every status and the total", () => {
    expect(countByStatus(list)).toEqual({ all: 4, pending: 1, approved: 2, rejected: 1 });
  });

  test("an empty list counts zero everywhere", () => {
    expect(countByStatus([])).toEqual({ all: 0, pending: 0, approved: 0, rejected: 0 });
  });
});

describe("filterAdjustments", () => {
  const ids = (status: Adjustment["status"] | undefined, text: string) =>
    filterAdjustments(list, { status, text }).map((a) => a.id);

  test("no status and no text keeps everything", () => {
    expect(ids(undefined, "")).toEqual(["1", "2", "3", "4"]);
  });

  test("a status keeps only that status", () => {
    expect(ids("approved", "")).toEqual(["2", "3"]);
  });

  test("text matches the reason without caring about case", () => {
    expect(ids(undefined, "prize")).toEqual(["2", "3"]);
  });

  test("text matches the user id, trimmed", () => {
    expect(ids(undefined, "  u_dave ")).toEqual(["4"]);
  });

  test("status and text combine", () => {
    expect(ids("approved", "carol")).toEqual(["3"]);
    expect(ids("pending", "prize")).toEqual([]);
  });
});
