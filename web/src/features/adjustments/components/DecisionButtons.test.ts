import { describe, expect, test } from "bun:test";
import type { Session } from "../../auth/session";
import { offersApprove, ownWallet } from "./DecisionButtons";

const staff = (subject: string, appUser: string): Session => ({
  accessToken: "t",
  expiresAt: 0,
  refreshToken: "r",
  backendAccess: "b",
  backendRefresh: "br",
  subject,
  appUser,
  permissions: ["bp.approve"],
});

describe("offersApprove", () => {
  const request = { requested_by: "staff-a", user_id: "u_42" };
  test("another staff member may approve", () => {
    expect(offersApprove(request, staff("staff-b", "u_7"))).toBe(true);
  });
  test("never the requester", () => {
    expect(offersApprove(request, staff("staff-a", ""))).toBe(false);
  });
  test("never the owner of the wallet it moves", () => {
    expect(offersApprove(request, staff("staff-b", "u_42"))).toBe(false);
  });
  test("never the owner by sub either (the server refuses SELF_ADJUSTMENT)", () => {
    expect(offersApprove({ requested_by: "staff-a", user_id: "staff-c" }, staff("staff-c", ""))).toBe(false);
  });
  test("a pass without app_sub matches no wallet", () => {
    expect(offersApprove({ requested_by: "staff-a", user_id: "" }, staff("staff-b", ""))).toBe(true);
  });
});

describe("ownWallet", () => {
  test("the staff member's own wallet by sub or by app_sub", () => {
    expect(ownWallet({ user_id: "staff-a" }, staff("staff-a", ""))).toBe(true);
    expect(ownWallet({ user_id: "u_42" }, staff("staff-a", "u_42"))).toBe(true);
  });
  test("someone else's wallet, a pass without app_sub, or no session", () => {
    expect(ownWallet({ user_id: "u_42" }, staff("staff-a", "u_7"))).toBe(false);
    expect(ownWallet({ user_id: "" }, staff("staff-a", ""))).toBe(false);
    expect(ownWallet({ user_id: "u_42" }, null)).toBe(false);
  });
});
