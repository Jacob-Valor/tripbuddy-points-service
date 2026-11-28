import { describe, expect, test } from "bun:test";
import { nextBlink } from "./blink";

describe("nextBlink", () => {
  test("blinks at the end of every second idle loop, starting with the first", () => {
    const at = (loops: number) => nextBlink({ loops, reduce: false, visible: true });
    expect([1, 2, 3, 4, 5].map(at)).toEqual([true, false, true, false, true]);
  });

  test("never blinks before a loop has finished", () => {
    expect(nextBlink({ loops: 0, reduce: false, visible: true })).toBe(false);
  });

  test("never blinks under Reduce Motion", () => {
    expect(nextBlink({ loops: 1, reduce: true, visible: true })).toBe(false);
  });

  test("never blinks while the page is hidden", () => {
    expect(nextBlink({ loops: 1, reduce: false, visible: false })).toBe(false);
  });
});
