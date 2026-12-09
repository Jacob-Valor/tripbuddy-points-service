import { describe, expect, test } from "bun:test";
import type { Session } from "../../auth/session";
import { offersApprove } from "./DecisionButtons";

const staff = (subject: string, appUser: string): Session => ({
  accessToken: "t",
  expiresAt: 0,
  refreshToken: "r",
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
  test("a pass without app_sub matches no wallet", () => {
    expect(offersApprove({ requested_by: "staff-a", user_id: "" }, staff("staff-b", ""))).toBe(true);
  });
});
