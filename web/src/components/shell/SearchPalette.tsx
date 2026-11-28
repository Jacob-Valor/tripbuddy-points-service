import { useNavigate } from "@tanstack/react-router";
import { FileText, Search, Wallet } from "lucide-react";
import { Dialog as D } from "radix-ui";
import { useEffect, useId, useMemo, useState } from "react";
import { useAuth, useCan } from "../../features/auth/SessionProvider";
import { cn } from "../../lib/cn";
import { useI18n } from "../../lib/i18n";
import { visibleNav } from "./nav";
import { matchPalette, type PageItem, type PaletteItem } from "./palette";

const isMac = typeof navigator !== "undefined" && /Mac|iPhone|iPad/.test(navigator.platform);
// The only field in a modal dialog: the caret marks focus, a ring around it would only add noise.
const field = "h-full flex-1 bg-transparent text-base outline-none placeholder:text-muted"; // design-qa: allow FOCUS_REMOVED

export function SearchPalette() {
  const { t } = useI18n();
  const { session } = useAuth();
  const mayReadWallets = useCan("bp.read");
  const navigate = useNavigate();
  const listId = useId();
  const [open, setOpen] = useState(false);
  const [q, setQ] = useState("");
  const [active, setActive] = useState(0);

  const pages = useMemo<PageItem[]>(
    () =>
      visibleNav(session)
        .flatMap((g) => g.items)
        .map((i) => ({ kind: "page", label: t(i.key), to: i.to })),
    [session, t],
  );
  const items = matchPalette(q, pages, { wallets: mayReadWallets });

  // ⌘K / Ctrl+K anywhere; "/" when not typing in a field.
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      const typing = e.target instanceof HTMLElement && e.target.closest("input, textarea, [contenteditable]");
      if (((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") || (e.key === "/" && !typing)) {
        e.preventDefault();
        setOpen(true);
      }
    };
    addEventListener("keydown", onKey);
    return () => removeEventListener("keydown", onKey);
  }, []);

  const go = (item: PaletteItem | undefined) => {
    if (!item) return;
    setOpen(false);
    setQ("");
    if (item.kind === "wallet") navigate({ to: item.to, params: item.params });
    else navigate({ to: item.to });
  };

  return (
    <D.Root
      open={open}
      onOpenChange={(o) => {
        setOpen(o);
        if (!o) setQ("");
      }}
    >
      <D.Trigger
        aria-keyshortcuts="Meta+K Control+K /"
        className="flex h-9 w-full max-w-sm items-center gap-2 rounded-control border border-line-strong bg-surface px-3 text-sm text-muted hover:text-ink-2 max-[820px]:w-9 max-[820px]:justify-center max-[820px]:px-0 [&_svg]:size-4"
      >
        <Search aria-hidden className="shrink-0" />
        <span className="flex-1 text-left max-[820px]:sr-only">{t("shell.search")}</span>
        <kbd className="rounded-nested border border-line px-1.5 font-sans text-2xs max-[820px]:hidden">
          {isMac ? "⌘K" : "Ctrl K"}
        </kbd>
      </D.Trigger>
      <D.Portal>
        <D.Overlay className="fixed inset-0 z-40 bg-scrim" />
        <D.Content
          aria-describedby={undefined}
          className="fixed top-[12vh] left-1/2 z-40 w-[min(36rem,calc(100vw-2rem))] -translate-x-1/2 overflow-hidden rounded-card border border-line bg-surface shadow-pop"
        >
          <D.Title className="sr-only">{t("shell.search")}</D.Title>
          <div className="flex h-12 items-center gap-3 border-b border-line px-4 [&_svg]:size-4">
            <Search aria-hidden className="shrink-0 text-muted" />
            <input
              role="combobox"
              aria-expanded
              aria-controls={listId}
              aria-autocomplete="list"
              aria-activedescendant={items[active] ? `${listId}-${active}` : undefined}
              aria-label={t("shell.search")}
              placeholder={t("shell.search")}
              autoComplete="off"
              spellCheck={false}
              value={q}
              onChange={(e) => {
                setQ(e.target.value);
                setActive(0);
              }}
              onKeyDown={(e) => {
                if (e.key === "ArrowDown") setActive((a) => Math.min(a + 1, items.length - 1));
                else if (e.key === "ArrowUp") setActive((a) => Math.max(a - 1, 0));
                else if (e.key === "Enter") go(items[active]);
                else return;
                e.preventDefault();
              }}
              className={field}
            />
            <kbd className="rounded-nested border border-line px-1.5 font-sans text-2xs text-muted">Esc</kbd>
          </div>
          <div id={listId} role="listbox" aria-label={t("shell.search")} className="grid max-h-80 overflow-y-auto p-2">
            {items.length === 0 && <p className="m-0 px-3 py-6 text-center text-sm text-muted">{t("palette.empty")}</p>}
            {items.map((item, i) => {
              const Icon = item.kind === "wallet" ? Wallet : FileText;
              return (
                // biome-ignore lint/a11y/useKeyWithClickEvents: keys go to the combobox input (aria-activedescendant)
                <div
                  key={`${item.kind}:${item.to}:${item.label}`}
                  id={`${listId}-${i}`}
                  role="option"
                  tabIndex={-1}
                  aria-selected={i === active}
                  onMouseMove={() => setActive(i)}
                  onClick={() => go(item)}
                  className={cn(
                    "flex h-10 cursor-pointer items-center gap-3 rounded-control px-3 text-base [&_svg]:size-4 [&_svg]:text-muted",
                    i === active && "bg-hover",
                  )}
                >
                  <Icon aria-hidden />
                  {item.kind === "wallet" ? (
                    <span>
                      {t("palette.openWallet")} <span className="mono">{item.label}</span>
                    </span>
                  ) : (
                    item.label
                  )}
                </div>
              );
            })}
          </div>
        </D.Content>
      </D.Portal>
    </D.Root>
  );
}
