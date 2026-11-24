import { cn } from "../../lib/cn";

export function Skeleton({ className }: { className?: string }) {
  return <div aria-hidden className={cn("animate-pulse rounded-nested bg-hover motion-reduce:animate-none", className)} />;
}
