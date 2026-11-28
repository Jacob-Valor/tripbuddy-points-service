import { describe, expect, test } from "bun:test";
import { countText, sidebarStatus } from "./status";

const ok = (n: number, at: number) => ({ n, failed: false, at, capped: false });
const waiting = { n: undefined, failed: false, at: 0, capped: false };

describe("sidebarStatus", () => {
  test("'checked' is as old as the oldest of the three counts, not just the alerts", () => {
    const s = sidebarStatus({ alerts: ok(1, 5000), pending: ok(3, 2000), off: ok(0, 4000) });
    expect(s).toEqual({ state: "open", open: 1, at: 2000 });
  });

  test("no open alerts reads as all clear", () => {
    expect(sidebarStatus({ alerts: ok(0, 10), pending: ok(0, 10), off: ok(0, 10) }).state).toBe("clear");
  });

  test("until every count has answered it says it is checking, so 'checked' never covers one of three", () => {
    expect(sidebarStatus({ alerts: waiting, pending: ok(3, 10), off: ok(0, 10) }).state).toBe("checking");
    expect(sidebarStatus({ alerts: ok(0, 10), pending: waiting, off: ok(0, 10) }).state).toBe("checking");
  });

  test("when the alerts fail it says it can't check, with no 'checked' time beside it", () => {
    const s = sidebarStatus({ alerts: { ...waiting, failed: true }, pending: ok(0, 10), off: ok(0, 10) });
    expect(s).toEqual({ state: "unknown" });
  });

  test("a count that failed does not make 'checked' look newer", () => {
    const s = sidebarStatus({ alerts: ok(0, 9000), pending: { ...waiting, failed: true }, off: ok(0, 9500) });
    expect(s).toMatchObject({ at: 9000 });
  });
});

describe("countText", () => {
  // Lists are fetched up to the contract maximum; a full page may hide more.
  test("a count that reached the fetch limit says there may be more", () => {
    expect(countText({ ...ok(200, 1), capped: true })).toBe("200+");
    expect(countText(ok(3, 1))).toBe("3");
  });
});
