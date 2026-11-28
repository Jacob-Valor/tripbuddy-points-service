import { describe, expect, test } from "bun:test";
import type { Session } from "../../features/auth/session";
import { groupOf, visibleNav } from "./nav";

const as = (permissions: string[]): Session => ({
  staffToken: "t",
  staffExpiresAt: 0,
  backendAccess: "a",
  backendRefresh: "r",
  subject: "staff-a",
  permissions,
});
const paths = (s: Session | null) => visibleNav(s).flatMap((g) => g.items.map((i) => i.to));

describe("visibleNav", () => {
  test("a reader sees every page except the monthly report", () => {
    expect(paths(as(["bp.read"]))).toEqual(["/", "/alerts", "/adjustments", "/wallets", "/kill-switches"]);
  });

  test("the monthly report appears with bp.report", () => {
    expect(paths(as(["bp.read", "bp.report"]))).toContain("/reports");
  });

  test("a group with no visible page is dropped", () => {
    expect(visibleNav(as(["bp.report"])).map((g) => g.key)).toEqual(["points"]);
  });

  test("no session sees nothing", () => {
    expect(visibleNav(null)).toEqual([]);
  });
});

describe("groupOf", () => {
  test("names the group of a page and of its sub-pages", () => {
    expect(groupOf("/")).toBe("monitor");
    expect(groupOf("/wallets/u_1")).toBe("points");
    expect(groupOf("/kill-switches")).toBe("controls");
    expect(groupOf("/profile")).toBeUndefined();
  });
});
