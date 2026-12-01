import { beforeAll, beforeEach, describe, expect, test } from "bun:test";
import { can, claimsOf, loadSession, refreshDelay, type Session, saveSession } from "./session";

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
  test("reads sub and bp from a staff token", () => {
    const c = claimsOf(jwt({ sub: "staff-a", bp: ["bp.read"], aud: ["points-dashboard"], exp: 1_800_000_000 }));
    expect(c).toEqual({ sub: "staff-a", bp: ["bp.read"] });
  });
  test("a token without the dashboard audience is refused", () => {
    expect(() => claimsOf(jwt({ sub: "u1", exp: 1 }))).toThrow("points-dashboard");
    expect(() => claimsOf("not-a-token")).toThrow();
  });
  test("refreshes one minute before the 15-minute token ends", () => {
    const now = 1_000_000;
    expect(refreshDelay(session(now + 15 * 60_000), now)).toBe(14 * 60_000);
    expect(refreshDelay(session(now + 30_000), now)).toBe(0);
  });
  test("permissions come from the token", () => {
    expect(can(session(0), "bp.adjust")).toBe(true);
    expect(can(session(0), "bp.approve")).toBe(false);
    expect(can(null, "bp.read")).toBe(false);
  });
});

describe("stored session", () => {
  const store = new Map<string, string>();
  const KEY = "points-dashboard.session";
  beforeAll(() => {
    globalThis.sessionStorage = {
      getItem: (k: string) => store.get(k) ?? null,
      setItem: (k: string, v: string) => void store.set(k, v),
      removeItem: (k: string) => void store.delete(k),
    } as Storage;
  });
  beforeEach(() => store.clear());

  test("a saved live session is read back whole", () => {
    const s = session(Date.now() + 60_000);
    saveSession(s);
    expect(loadSession()).toEqual(s);
  });
  test("an expired stored session counts as signed out", () => {
    saveSession(session(Date.now() - 1));
    expect(loadSession()).toBeNull();
  });
  test("signing out removes the stored session", () => {
    saveSession(session(Date.now() + 60_000));
    saveSession(null);
    expect(store.has(KEY)).toBe(false);
    expect(loadSession()).toBeNull();
  });
  test("a corrupt stored value counts as signed out instead of crashing", () => {
    store.set(KEY, "{not json");
    expect(loadSession()).toBeNull();
  });
});
