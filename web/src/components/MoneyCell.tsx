import { cn } from "../lib/cn";
import { formatPoints, signedPoints } from "../lib/money";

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
