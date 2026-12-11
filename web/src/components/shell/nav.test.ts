import { describe, expect, test } from "bun:test";
import type { Session } from "../../features/auth/session";
import { groupOf, visibleNav } from "./nav";

const as = (permissions: string[]): Session => ({
  accessToken: "t",
  expiresAt: 0,
  refreshToken: "r",
  backendAccess: "b",
  backendRefresh: "br",
  subject: "staff-a",
  appUser: "",
  permissions,
});
const paths = (s: Session | null) => visibleNav(s).flatMap((g) => g.items.map((i) => i.to));

describe("visibleNav", () => {
  test("a reader sees every page except the monthly report and the sponsor statements", () => {
    expect(paths(as(["bp.read"]))).toEqual([
      "/",
      "/alerts",
      "/adjustments",
      "/reviews",
      "/wallets",
      "/creators",
      "/founding-creators",
      "/guarantee",
      "/users",
      "/vouchers",
      "/rewards",
      "/issues",
      "/accounts",
      "/campaigns",
      "/vendors",
      "/kill-switches",
    ]);
  });

  test("creator payouts appear with bp.payout only", () => {
    expect(paths(as(["bp.payout"]))).toEqual(["/payouts"]);
    expect(paths(as(["bp.read", "bp.approve"]))).not.toContain("/payouts");
  });

  test("the monthly report appears with bp.report", () => {
    expect(paths(as(["bp.read", "bp.report"]))).toContain("/reports");
  });

  test("a group with no visible page is dropped", () => {
    expect(visibleNav(as(["bp.report"])).map((g) => g.key)).toEqual(["points", "funds"]);
  });

  test("in Funds, a bp.report-only person sees only the sponsor statements", () => {
    expect(
      visibleNav(as(["bp.report"]))
        .find((g) => g.key === "funds")
        ?.items.map((i) => i.to),
    ).toEqual(["/statements"]);
  });

  test("no session sees nothing", () => {
    expect(visibleNav(null)).toEqual([]);
  });
});

describe("groupOf", () => {
  test("names the group of a page and of its sub-pages", () => {
    expect(groupOf("/")).toBe("monitor");
    expect(groupOf("/wallets/u_1")).toBe("points");
    expect(groupOf("/reviews")).toBe("points");
    expect(groupOf("/users/u_1")).toBe("points");
    expect(groupOf("/vouchers/42")).toBe("points");
    expect(groupOf("/kill-switches")).toBe("controls");
    expect(groupOf("/accounts/sponsor:s_cola")).toBe("funds");
    expect(groupOf("/profile")).toBeUndefined();
  });
});
