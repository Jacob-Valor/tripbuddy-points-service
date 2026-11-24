import { cn } from "../lib/cn";
import { formatPoints } from "../lib/money";

// Points, right-aligned with tabular digits; negative amounts in red, never colour alone (sign kept).
export function Points({ value, className }: { value: number; className?: string }) {
  return <span className={cn("num whitespace-nowrap", value < 0 && "text-danger", className)}>{formatPoints(value)}</span>;
}
