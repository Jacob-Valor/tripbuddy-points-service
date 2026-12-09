import { expect, test } from "bun:test";
import { formatShare, isMonday, latestLaoMonday, linkedBy } from "./farming";

test("isMonday accepts only real Mondays", () => {
  expect(isMonday("2026-11-23")).toBe(true);
  expect(isMonday("2026-11-24")).toBe(false);
  expect(isMonday("2026-02-30")).toBe(false);
  expect(isMonday("2026-11-2")).toBe(false);
  expect(isMonday("")).toBe(false);
});

test("latestLaoMonday follows the Lao date (UTC+7)", () => {
  expect(latestLaoMonday(new Date("2026-11-22T16:59:00Z"))).toBe("2026-11-16"); // Sunday 23:59 Lao
  expect(latestLaoMonday(new Date("2026-11-22T17:00:00Z"))).toBe("2026-11-23"); // Monday 00:00 Lao
  expect(latestLaoMonday(new Date("2026-11-29T12:00:00Z"))).toBe("2026-11-23"); // Sunday 19:00 Lao
  expect(latestLaoMonday(new Date("2027-01-01T03:00:00Z"))).toBe("2026-12-28"); // across the year
});

test("formatShare shows tenths of a percent", () => {
  expect(formatShare(1000)).toBe("100.0%");
  expect(formatShare(667)).toBe("66.7%");
  expect(formatShare(500)).toBe("50.0%");
});

test("linkedBy names phone and device", () => {
  expect(linkedBy({ user_id: "u", same_phone: true, same_device: true, vendor_staff: false })).toEqual(["phone", "device"]);
  expect(linkedBy({ user_id: "u", same_phone: false, same_device: true, vendor_staff: true })).toEqual(["device"]);
});
