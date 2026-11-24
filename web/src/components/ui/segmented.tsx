import type { ReactNode } from "react";
import { cn } from "../../lib/cn";

// A small set of mutually exclusive choices (theme, language, status tabs).
export function Segmented<T extends string>({
  label,
  value,
  options,
  onChange,
  className,
}: {
  label: string;
  value: T;
  options: { value: T; label: ReactNode }[];
  onChange: (v: T) => void;
  className?: string;
}) {
  return (
    <fieldset className={cn("m-0 inline-flex flex-wrap gap-0.5 rounded-control border-0 bg-hover p-0.5", className)}>
      <legend className="sr-only">{label}</legend>
      {options.map((o) => (
        <button
          key={o.value}
          type="button"
          aria-pressed={value === o.value}
          onClick={() => onChange(o.value)}
          className="inline-flex h-7 items-center gap-1.5 rounded-nested px-3 text-sm text-ink-2 hover:text-ink aria-pressed:bg-surface aria-pressed:font-semibold aria-pressed:text-ink aria-pressed:shadow-card [&_svg]:size-3.5"
        >
          {o.label}
        </button>
      ))}
    </fieldset>
  );
}
