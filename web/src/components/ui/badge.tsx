import type { HTMLAttributes } from "react";
import { cn } from "../../lib/cn";

const tones = {
  neutral: "bg-line text-ink",
  ok: "bg-ok/15 text-ok",
  warn: "bg-accent/30 text-ink",
  danger: "bg-danger/15 text-danger",
};

export function Badge({
  tone = "neutral",
  className,
  ...props
}: HTMLAttributes<HTMLSpanElement> & { tone?: keyof typeof tones }) {
  return <span className={cn("inline-flex rounded px-2 py-0.5 text-xs font-medium", tones[tone], className)} {...props} />;
}
