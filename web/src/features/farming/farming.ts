import type { components } from "../../lib/api/generated/admin";

export type FarmingReport = components["schemas"]["FarmingReport"];
export type FarmingRow = components["schemas"]["FarmingRow"];
export type FarmingLink = components["schemas"]["FarmingLink"];

const VIENTIANE_MS = 7 * 3_600_000;
export const DAY = /^\d{4}-(0[1-9]|1[0-2])-(0[1-9]|[12]\d|3[01])$/;

// isMonday: a YYYY-MM-DD calendar date that is a Monday (the server refuses any other day).
export function isMonday(day: string): boolean {
  if (!DAY.test(day)) return false;
  const d = new Date(`${day}T00:00:00Z`);
  return !Number.isNaN(d.getTime()) && d.toISOString().slice(0, 10) === day && d.getUTCDay() === 1;
}

// latestLaoMonday is the server's default week: the last Monday on or before today's Lao date.
export function latestLaoMonday(now: Date): string {
  const lao = new Date(now.getTime() + VIENTIANE_MS);
  const back = (lao.getUTCDay() + 6) % 7;
  return new Date(Date.UTC(lao.getUTCFullYear(), lao.getUTCMonth(), lao.getUTCDate() - back)).toISOString().slice(0, 10);
}

// formatShare shows share_permille (integer tenths of a percent) as "75.0%" without floats.
export function formatShare(permille: number): string {
  return `${Math.trunc(permille / 10)}.${permille % 10}%`;
}

// linkedBy names how an account is linked: "phone", "device" or both.
export function linkedBy(l: FarmingLink): ("phone" | "device")[] {
  const out: ("phone" | "device")[] = [];
  if (l.same_phone) out.push("phone");
  if (l.same_device) out.push("device");
  return out;
}
