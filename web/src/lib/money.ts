// Points are whole numbers; LAK face value is points × POINT_VALUE_LAK (Appendix A [10]).
export const POINT_VALUE_LAK = 10;

const lo = new Intl.NumberFormat("lo-LA", { maximumFractionDigits: 0 });

function whole(n: number): number {
  if (!Number.isInteger(n)) throw new Error(`not a whole number: ${n}`);
  return n;
}

export function formatPoints(n: number): string {
  return lo.format(whole(n));
}

export function pointsToLAK(points: number): number {
  return whole(points) * POINT_VALUE_LAK;
}

export function formatLAK(lak: number): string {
  return `${lo.format(whole(lak))} LAK`;
}
