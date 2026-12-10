import type { Tone } from "../../components/ui/pill";
import { laoDay } from "../../lib/dates";
import type { CreatorCashDay } from "./api";

const MONTH = /^[0-9]{4}-(0[1-9]|1[0-2])$/;

// The Lao month an instant falls in, "2027-01": the month the app shows by default.
export function laoMonth(at: string | number | Date): string {
  return laoDay(at).slice(0, 7);
}

// A month typed or picked by staff: only YYYY-MM goes to the server, anything else is the fallback.
export function monthOr(value: string, fallback: string): string {
  return MONTH.test(value) ? value : fallback;
}

// The close's budget factor (factor_num / factor_den, at most 1) as a whole percent rounded down:
// "100%", "60%". Display only; the server keeps the exact fraction.
export function factorPercent(num: number, den: number): string {
  return `${Math.floor((num * 100) / den)}%`;
}

// One tone per day outcome of the contract: an outcome it adds fails to compile here.
export const OUTCOME_TONES: Record<CreatorCashDay["outcome"], Tone> = {
  counted: "ok",
  paused: "warn",
  user_banned: "bad",
  not_eligible: "neutral",
  outside_window: "neutral",
};
