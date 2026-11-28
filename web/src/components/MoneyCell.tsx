import { useSettings } from "../features/auth/me";
import { cn } from "../lib/cn";
import { formatLAK, formatPoints, pointsToLAK, signedPoints } from "../lib/money";

// Points with tabular digits; negative amounts in red, never colour alone (sign kept). `signed`
// marks a movement (+2,000 in green) rather than a balance.
export function Points({ value, signed, className }: { value: number; signed?: boolean; className?: string }) {
  return (
    <span
      className={cn(
        "num font-semibold whitespace-nowrap",
        value < 0 && "text-red",
        signed && value > 0 && "text-green",
        className,
      )}
    >
      {signed || value < 0 ? signedPoints(value) : formatPoints(value)}
    </span>
  );
}

// What the points are worth in LAK at the server's rate; nothing until the rate is known.
export function Lak({ points, prefix = "", className }: { points: number; prefix?: string; className?: string }) {
  const settings = useSettings();
  if (!settings) return null;
  return (
    <span className={cn("num", className)}>
      {prefix}
      {formatLAK(pointsToLAK(points, settings.point_value_lak))}
    </span>
  );
}
