// The server sends UTC instants; staff read Vientiane time (UTC+7, no DST).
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

// laoMonth is YYYY-MM of the instant in Vientiane, the key of the monthly report.
export function laoMonth(d: Date): string {
  const t = new Date(d.getTime() + 7 * 3600_000);
  return `${t.getUTCFullYear()}-${String(t.getUTCMonth() + 1).padStart(2, "0")}`;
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
