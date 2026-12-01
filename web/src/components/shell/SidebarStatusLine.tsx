import { Link } from "@tanstack/react-router";
import { useEffect, useState } from "react";
import { agoParts } from "../../lib/ago";
import { cn } from "../../lib/cn";
import { useI18n } from "../../lib/i18n";
import { Tip } from "./SidebarTip";
import type { SidebarStatus } from "./status";

// "1 alert open / checked 20 s ago", "All clear", "Checking…" or "Can't check alerts". The "checked"
// age is the oldest of the sidebar's counts; it refreshes every 10 s.
export function StatusLine({ rail, status }: { rail: boolean; status: SidebarStatus }) {
  const { t } = useI18n();
  const [now, setNow] = useState(Date.now);
  useEffect(() => {
    const id = setInterval(() => setNow(Date.now()), 10_000);
    return () => clearInterval(id);
  }, []);
  // "checked" only beside a verdict: never next to "Checking…" or "Can't check alerts".
  const at = "at" in status ? status.at : 0;
  const ago = agoParts(now - at);
  const checked = at ? t("sidebar.checked", { ago: t(`time.ago.${ago.unit}`, { n: ago.n }) }) : undefined;
  const tone = status.state === "open" ? "bg-red" : status.state === "clear" ? "bg-green" : "bg-muted";
  const text =
    status.state === "checking"
      ? t("sidebar.checking")
      : status.state === "unknown"
        ? t("sidebar.statusUnknown")
        : status.state === "clear"
          ? t("overview.allClearTitle")
          : status.open === 1
            ? t("sidebar.alertsOpenOne")
            : t("sidebar.alertsOpenMany", { n: status.open });
  return (
    <Tip label={text} details={[checked]} show={rail}>
      <Link
        to="/alerts"
        aria-label={rail ? [text, checked].filter(Boolean).join(". ") : undefined}
        className={cn(
          "flex items-center gap-2 rounded-control border border-line bg-raised text-xs text-ink-2 hover:bg-hover",
          rail ? "size-10 justify-center" : "min-h-9 px-2.5 py-2",
        )}
      >
        <span aria-hidden className={cn("size-2 shrink-0 rounded-pill", tone)} />
        {!rail && (
          // Two lines, so neither phrase is ever broken across them (Lao especially).
          <span className="grid min-w-0">
            <b className="font-semibold text-ink">{text}</b>
            {checked && <span>{checked}</span>}
          </span>
        )}
      </Link>
    </Tip>
  );
}
