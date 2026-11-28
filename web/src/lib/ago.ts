// How long ago, as a number and a unit, so each language words it itself ("time.ago.min").
export function agoParts(ms: number): { unit: "now" | "s" | "min" | "h" | "d"; n: number } {
  const s = Math.max(0, Math.floor(ms / 1000));
  if (s < 10) return { unit: "now", n: 0 };
  if (s < 60) return { unit: "s", n: s };
  if (s < 3600) return { unit: "min", n: Math.floor(s / 60) };
  if (s < 86_400) return { unit: "h", n: Math.floor(s / 3600) };
  return { unit: "d", n: Math.floor(s / 86_400) };
}
