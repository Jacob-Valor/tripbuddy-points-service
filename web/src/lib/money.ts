// Points are whole numbers; LAK face value is points × POINT_VALUE_LAK (Appendix A [10]).
export const POINT_VALUE_LAK = 10;

// "en-US" only for its fixed "," grouping: lo-LA's separator depends on the runtime's ICU data.
const lo = new Intl.NumberFormat("en-US", { maximumFractionDigits: 0, useGrouping: true });

function whole(n: number): number {
  if (!Number.isInteger(n)) throw new Error(`not a whole number: ${n}`);
  return n;
}

export function formatPoints(n: number): string {
  return lo.format(whole(n));
}

// A movement for display: "+2,000", "−1,500" (U+2212, the same glyph the charts draw), "0".
export function signedPoints(n: number): string {
  return `${n > 0 ? "+" : n < 0 ? "−" : ""}${formatPoints(Math.abs(n))}`;
}

export function pointsToLAK(points: number): number {
  return whole(points) * POINT_VALUE_LAK;
}

export function formatLAK(lak: number): string {
  return `${lo.format(whole(lak))} LAK`;
}
