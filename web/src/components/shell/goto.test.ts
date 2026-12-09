import { describe, expect, test } from "bun:test";
import { gotoKey, nextGoto } from "./goto";
import { NAV_ITEMS } from "./nav";

describe("nextGoto", () => {
  test("G then a letter jumps to its page", () => {
    const armed = nextGoto({ armedAt: null }, "g", 1000);
    expect(armed).toEqual({ armedAt: 1000 });
    expect(nextGoto(armed, "o", 1200)).toEqual({ armedAt: null, to: "/" });
    expect(nextGoto(armed, "a", 1200).to).toBe("/adjustments");
    expect(nextGoto(armed, "w", 1200).to).toBe("/wallets");
    expect(nextGoto(armed, "k", 1200).to).toBe("/kill-switches");
    expect(nextGoto(armed, "r", 1200).to).toBe("/reports");
    expect(nextGoto(armed, "v", 1200).to).toBe("/reviews");
  });

  test("the second key must come within 1.5 s of G", () => {
    expect(nextGoto({ armedAt: 1000 }, "o", 2500).to).toBe("/");
    expect(nextGoto({ armedAt: 1000 }, "o", 2501)).toEqual({ armedAt: null });
  });

  test("a letter without G does nothing, and an unknown letter disarms", () => {
    expect(nextGoto({ armedAt: null }, "o", 1000)).toEqual({ armedAt: null });
    expect(nextGoto({ armedAt: 1000 }, "x", 1100)).toEqual({ armedAt: null });
  });

  test("upper case works the same", () => {
    expect(nextGoto(nextGoto({ armedAt: null }, "G", 0), "W", 10).to).toBe("/wallets");
  });

  test("G then L opens Alerts", () => {
    expect(nextGoto({ armedAt: 0 }, "l", 10).to).toBe("/alerts");
  });

  test("G then P opens Vendor payables (V stays Reviews)", () => {
    expect(nextGoto({ armedAt: 0 }, "p", 10).to).toBe("/vendors");
  });

  test("G then H opens Vouchers and G then D opens Rewards (E is Creators)", () => {
    expect(nextGoto({ armedAt: 0 }, "h", 10).to).toBe("/vouchers");
    expect(nextGoto({ armedAt: 0 }, "d", 10).to).toBe("/rewards");
  });

  test("every page has its own letter", () => {
    const letters = NAV_ITEMS.map((i) => i.goto);
    expect(new Set(letters).size).toBe(letters.length);
  });
});

describe("gotoKey", () => {
  // On a Lao layout e.key is a Lao letter ("ເ" on the G key); the physical key is still KeyG.
  test("on a non-Latin layout (Lao) the physical key is used", () => {
    expect(gotoKey({ code: "KeyG", key: "ເ" })).toBe("g");
    expect(gotoKey({ code: "KeyW", key: "ໄ" })).toBe("w");
  });

  test("on a Latin layout the letter printed on the key counts (AZERTY's A is KeyQ)", () => {
    expect(gotoKey({ code: "KeyQ", key: "a" })).toBe("a");
    expect(gotoKey({ code: "KeyG", key: "G" })).toBe("g");
  });

  test("keys that are not letters pass through unchanged", () => {
    expect(gotoKey({ code: "Escape", key: "Escape" })).toBe("Escape");
  });
});
