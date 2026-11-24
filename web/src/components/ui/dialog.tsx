import { Dialog as D } from "radix-ui";
import type { ReactNode } from "react";
import { cn } from "../../lib/cn";

type Props = {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  title: string;
  description?: string;
  children: ReactNode;
};

const overlay = "fixed inset-0 z-40 bg-scrim";

export function Dialog({ open, onOpenChange, title, description, children }: Props) {
  return (
    <D.Root open={open} onOpenChange={onOpenChange}>
      <D.Portal>
        <D.Overlay className={overlay} />
        <D.Content className="fixed top-1/2 left-1/2 z-40 grid w-[min(30rem,calc(100vw-2rem))] -translate-x-1/2 -translate-y-1/2 gap-4 rounded-card border border-line bg-surface p-6 shadow-pop">
          <Head title={title} description={description} />
          {children}
        </D.Content>
      </D.Portal>
    </D.Root>
  );
}

// A side sheet for tasks that need the page behind them in view (new adjustment).
export function Sheet({ open, onOpenChange, title, description, children }: Props) {
  return (
    <D.Root open={open} onOpenChange={onOpenChange}>
      <D.Portal>
        <D.Overlay className={overlay} />
        <D.Content className="fixed inset-y-0 right-0 z-40 grid w-[min(30rem,100vw)] content-start gap-5 overflow-y-auto border-l border-line bg-surface p-6 shadow-pop">
          <Head title={title} description={description} />
          {children}
        </D.Content>
      </D.Portal>
    </D.Root>
  );
}

function Head({ title, description }: { title: string; description?: string }) {
  return (
    <div className="grid gap-1">
      <D.Title className="m-0 text-xl font-semibold">{title}</D.Title>
      <D.Description className={cn("m-0 text-sm text-muted", !description && "sr-only")}>{description ?? title}</D.Description>
    </div>
  );
}
