import { describe, expect, test } from "bun:test";
import { formatVientiane } from "./dates";

describe("dates", () => {
  test("shows UTC instants in Vientiane time (UTC+7)", () => {
    expect(formatVientiane("2026-11-23T17:30:00Z")).toBe("24/11/2026 00:30");
    expect(formatVientiane("2026-11-24T01:28:33.674591Z")).toBe("24/11/2026 08:28");
  });
});
