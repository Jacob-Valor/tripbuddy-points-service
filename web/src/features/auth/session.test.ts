import { beforeAll, beforeEach, describe, expect, test } from "bun:test";
import { can, loadSession, refreshDelay, type Session, saveSession } from "./session";

const session = (expiresAt: number): Session => ({
  accessToken: "t",
  expiresAt,
  refreshToken: "r",
  backendAccess: "b",
  backendRefresh: "br",
  subject: "staff-a",
  appUser: "",
  permissions: ["bp.read", "bp.adjust"],
});

describe("session", () => {
  test("refreshes one minute before the 15-minute pass ends", () => {
    const now = 1_000_000;
    expect(refreshDelay(session(now + 15 * 60_000), now)).toBe(14 * 60_000);
    expect(refreshDelay(session(now + 30_000), now)).toBe(0);
  });
  test("permissions come from the pass", () => {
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
