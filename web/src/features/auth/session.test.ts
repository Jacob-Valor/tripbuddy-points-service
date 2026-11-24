import { describe, expect, test } from "bun:test";
import { can, claimsOf, REFRESH_MARGIN_MS, refreshDelay, type Session } from "./session";

const b64 = (o: unknown) => Buffer.from(JSON.stringify(o)).toString("base64url");
const jwt = (claims: object) => `${b64({ alg: "EdDSA", kid: "k1" })}.${b64(claims)}.sig`;

const session = (staffExpiresAt: number): Session => ({
  staffToken: "t",
  staffExpiresAt,
  backendAccess: "a",
  backendRefresh: "r",
  subject: "staff-a",
  permissions: ["bp.read", "bp.adjust"],
});

describe("session", () => {
  test("reads sub, bp, aud and exp from a staff token", () => {
    const c = claimsOf(jwt({ sub: "staff-a", bp: ["bp.read"], aud: ["points-dashboard"], exp: 1_800_000_000 }));
    expect(c).toEqual({ sub: "staff-a", bp: ["bp.read"], aud: ["points-dashboard"], exp: 1_800_000_000 });
  });
  test("a token without the dashboard audience is refused", () => {
    expect(() => claimsOf(jwt({ sub: "u1", exp: 1 }))).toThrow("points-dashboard");
    expect(() => claimsOf("not-a-token")).toThrow();
  });
  test("refreshes one minute before the 15-minute token ends", () => {
    const now = 1_000_000;
    expect(refreshDelay(session(now + 15 * 60_000), now)).toBe(15 * 60_000 - REFRESH_MARGIN_MS);
    expect(refreshDelay(session(now + 30_000), now)).toBe(0);
  });
  test("permissions come from the token", () => {
    expect(can(session(0), "bp.adjust")).toBe(true);
    expect(can(session(0), "bp.approve")).toBe(false);
    expect(can(null, "bp.read")).toBe(false);
  });
});
