import { describe, expect, test } from "bun:test";
import { formatTimeVientiane, formatVientiane, laoDay } from "./dates";

describe("dates", () => {
  test("shows UTC instants in Vientiane time (UTC+7)", () => {
    expect(formatVientiane("2026-11-23T17:30:00Z")).toBe("24/11/2026 00:30");
    expect(formatVientiane("2026-11-24T01:28:33.674591Z")).toBe("24/11/2026 08:28");
    expect(formatTimeVientiane("2026-11-23T17:05:00Z")).toBe("00:05");
  });
});

describe("laoDay", () => {
  test("is the calendar day in Vientiane (UTC+7), not in UTC", () => {
    expect(laoDay("2026-11-24T16:59:59Z")).toBe("2026-11-24");
    expect(laoDay("2026-11-24T17:00:00Z")).toBe("2026-11-25");
  });

  test("takes an instant as text, epoch milliseconds or a Date", () => {
    const at = Date.parse("2026-11-24T17:00:00Z");
    expect(laoDay(at)).toBe("2026-11-25");
    expect(laoDay(new Date(at))).toBe("2026-11-25");
  });
});
