import { describe, expect, test } from "bun:test";
import { GOTO_WINDOW_MS, nextGoto } from "./goto";

describe("nextGoto", () => {
  test("G then a letter jumps to its page", () => {
    const armed = nextGoto({ armedAt: null }, "g", 1000);
    expect(armed).toEqual({ armedAt: 1000 });
    expect(nextGoto(armed, "o", 1200)).toEqual({ armedAt: null, to: "/" });
    expect(nextGoto(armed, "a", 1200).to).toBe("/adjustments");
    expect(nextGoto(armed, "w", 1200).to).toBe("/wallets");
    expect(nextGoto(armed, "k", 1200).to).toBe("/kill-switches");
    expect(nextGoto(armed, "r", 1200).to).toBe("/reports");
  });

  test("the second key must come soon after G", () => {
    expect(nextGoto({ armedAt: 1000 }, "o", 1000 + GOTO_WINDOW_MS + 1)).toEqual({ armedAt: null });
  });

  test("a letter without G does nothing, and an unknown letter disarms", () => {
    expect(nextGoto({ armedAt: null }, "o", 1000)).toEqual({ armedAt: null });
    expect(nextGoto({ armedAt: 1000 }, "x", 1100)).toEqual({ armedAt: null });
  });

  test("upper case works the same", () => {
    expect(nextGoto(nextGoto({ armedAt: null }, "G", 0), "W", 10).to).toBe("/wallets");
  });
});
