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
