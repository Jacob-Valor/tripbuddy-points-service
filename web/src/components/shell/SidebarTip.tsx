import { Tooltip } from "radix-ui";
import type { ReactNode } from "react";

// A tooltip only in the rail, where names are hidden; elsewhere the child shows its own name.
export function Tip({
  label,
  details = [],
  show,
  children,
}: {
  label: string;
  details?: (string | undefined)[];
  show: boolean;
  children: ReactNode;
}) {
  if (!show) return <>{children}</>;
  return (
    <Tooltip.Root>
      <Tooltip.Trigger asChild>{children}</Tooltip.Trigger>
      <Tooltip.Portal>
        <Tooltip.Content
          side="right"
          sideOffset={8}
          className="z-50 grid max-w-60 rounded-nested bg-ink px-2.5 py-1.5 text-xs font-semibold text-surface shadow-pop"
        >
          {label}
          {details.filter(Boolean).map((d) => (
            <span key={d} className="font-normal opacity-75">
              {d}
            </span>
          ))}
        </Tooltip.Content>
      </Tooltip.Portal>
    </Tooltip.Root>
  );
}
