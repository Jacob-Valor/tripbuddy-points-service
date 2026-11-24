// The server sends UTC instants; staff read Vientiane time (UTC+7, no DST). Everything that names a
// Lao day or time of day lives here, so the page's day groups, the chart's window and the unlock
// dates agree with each other and with the server's Lao day (adjust daily cap, earn caps).
export const DAY_MS = 86_400_000;
const VIENTIANE_MS = 7 * 3_600_000;

// The Vientiane calendar day of an instant, "2026-11-21".
export function laoDay(at: string | number | Date): string {
  return new Date(new Date(at).getTime() + VIENTIANE_MS).toISOString().slice(0, 10);
}

const vientiane = new Intl.DateTimeFormat("en-GB", {
  timeZone: "Asia/Vientiane",
  day: "2-digit",
  month: "2-digit",
  year: "numeric",
  hour: "2-digit",
  minute: "2-digit",
  hourCycle: "h23",
});

export function formatVientiane(iso: string): string {
  return vientiane.format(new Date(iso)).replace(",", "");
}

const time = new Intl.DateTimeFormat("en-GB", {
  timeZone: "Asia/Vientiane",
  hour: "2-digit",
  minute: "2-digit",
  hourCycle: "h23",
});

// Time of day in Vientiane, e.g. "16:29".
export function formatTimeVientiane(iso: string): string {
  return time.format(new Date(iso));
}

// Lao month abbreviations, spelled out: Chromium ships without Lao locale data, so Intl's lo-LA
// falls back to English ("Nov 21") there.
const LAO_MONTHS = ["ມ.ກ.", "ກ.ພ.", "ມ.ນ.", "ມ.ສ.", "ພ.ພ.", "ມິ.ຖ.", "ກ.ລ.", "ສ.ຫ.", "ກ.ຍ.", "ຕ.ລ.", "ພ.ຈ.", "ທ.ວ."];
const enDay = new Intl.DateTimeFormat("en-GB", { day: "numeric", month: "short", timeZone: "UTC" });

// A Vientiane calendar day ("2026-11-21") as "21 Nov" or "21 ພ.ຈ.".
export function formatDay(day: string, lang: "lo" | "en"): string {
  const d = new Date(`${day}T00:00:00Z`);
  return lang === "lo" ? `${d.getUTCDate()} ${LAO_MONTHS[d.getUTCMonth()]}` : enDay.format(d);
}
