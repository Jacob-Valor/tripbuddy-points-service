import { describe, expect, test } from "bun:test";
import { formatLAK, formatPoints, pointsToLAK, signedPoints } from "./money";

describe("money", () => {
  // Fixed "," grouping as LAK is written in Laos ("20,000 ກີບ"); not the browser's ICU, which
  // differs between Chromium ("2,000") and Node/bun ("2.000") for lo-LA.
  test("points use comma grouping on every runtime and keep the sign", () => {
    expect(formatPoints(1234567)).toBe("1,234,567");
    expect(formatPoints(-2000)).toBe("-2,000");
    expect(formatPoints(0)).toBe("0");
  });
  test("a movement shows its sign, with a true minus as in the chart", () => {
    expect(signedPoints(2000)).toBe("+2,000");
    expect(signedPoints(-1500)).toBe("−1,500");
    expect(signedPoints(0)).toBe("0");
  });
  test("LAK is points × the server's rate and always labelled", () => {
    expect(pointsToLAK(1225, 10)).toBe(12250);
    expect(pointsToLAK(1225, 12)).toBe(14700);
    expect(formatLAK(12250)).toBe("12,250 LAK");
  });
  test("refuses fractions: points are whole numbers", () => {
    expect(() => formatPoints(1.5)).toThrow();
  });
});
