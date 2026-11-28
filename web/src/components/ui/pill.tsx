import type { HTMLAttributes } from "react";
import { cn } from "../../lib/cn";

const tones = {
  neutral: "bg-hover text-ink-2",
  ok: "bg-green-bg text-green",
  warn: "bg-orange-bg text-orange",
  bad: "bg-red-bg text-red",
};

export type Tone = keyof typeof tones;

// Status at a glance: tinted background, a dot, short text. Colour is never the only signal.
export function Pill({
  tone = "neutral",
  dot = true,
  className,
  children,
  ...props
}: HTMLAttributes<HTMLSpanElement> & { tone?: Tone; dot?: boolean }) {
  return (
    <span
      className={cn(
        "inline-flex items-center gap-1.5 rounded-pill px-2 py-0.5 text-xs font-semibold whitespace-nowrap",
        tones[tone],
        className,
      )}
      {...props}
    >
      {dot && <span aria-hidden className="size-1.5 rounded-pill bg-current" />}
      {children}
    </span>
  );
}
