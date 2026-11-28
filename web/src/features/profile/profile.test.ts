import { describe, expect, test } from "bun:test";
import { groupPermissions, minutesLeft } from "./profile";

describe("groupPermissions", () => {
  test("groups by the part before the first dot, groups and items sorted", () => {
    expect(groupPermissions(["pay.read", "bp.report", "bp.read", "bp.adjust"])).toEqual([
      { prefix: "bp", items: ["bp.adjust", "bp.read", "bp.report"] },
      { prefix: "pay", items: ["pay.read"] },
    ]);
  });

  test("a permission without a dot gets its own group; duplicates collapse", () => {
    expect(groupPermissions(["admin", "bp.read", "bp.read"])).toEqual([
      { prefix: "admin", items: ["admin"] },
      { prefix: "bp", items: ["bp.read"] },
    ]);
  });

  test("no permissions, no groups", () => {
    expect(groupPermissions([])).toEqual([]);
  });
});

describe("minutesLeft", () => {
  const now = Date.parse("2026-11-24T09:00:00Z");

  test("rounds up so a session never reads 0 while it still works", () => {
    expect(minutesLeft("2026-11-24T09:12:01Z", now)).toBe(13);
    expect(minutesLeft("2026-11-24T09:00:30Z", now)).toBe(1);
  });

  test("an ended session reads 0, never negative", () => {
    expect(minutesLeft("2026-11-24T08:59:00Z", now)).toBe(0);
  });
});
