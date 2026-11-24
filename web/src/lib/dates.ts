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

// A Vientiane calendar day ("2026-11-21") as "21 Nov", in the reader's language.
export function formatDay(day: string, lang: "lo" | "en"): string {
  return new Intl.DateTimeFormat(lang === "lo" ? "lo-LA" : "en-GB", { day: "numeric", month: "short", timeZone: "UTC" }).format(
    new Date(`${day}T00:00:00Z`),
  );
}
