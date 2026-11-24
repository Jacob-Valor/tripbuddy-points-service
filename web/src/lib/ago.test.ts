import { describe, expect, test } from "bun:test";
import { agoParts } from "./ago";

describe("agoParts", () => {
  test("under ten seconds is just now; then seconds, never below zero", () => {
    expect(agoParts(9_999)).toEqual({ unit: "now", n: 0 });
    expect(agoParts(-500)).toEqual({ unit: "now", n: 0 });
    expect(agoParts(20_400)).toEqual({ unit: "s", n: 20 });
  });

  test("minutes, then hours, then days, rounded down", () => {
    expect(agoParts(60_000)).toEqual({ unit: "min", n: 1 });
    expect(agoParts(59 * 60_000 + 59_000)).toEqual({ unit: "min", n: 59 });
    expect(agoParts(2 * 3_600_000 + 1)).toEqual({ unit: "h", n: 2 });
    expect(agoParts(3 * 86_400_000)).toEqual({ unit: "d", n: 3 });
  });
});
