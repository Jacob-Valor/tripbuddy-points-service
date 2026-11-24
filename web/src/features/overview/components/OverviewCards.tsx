import { Link } from "@tanstack/react-router";
import { Skeleton } from "../../../components/ui/skeleton";
import { useI18n } from "../../../lib/i18n";
import { useKillSwitches } from "../../kill-switches/api";
import { useOpenAlerts, usePendingAdjustments } from "../api";

// The first screen answers "is anything wrong?" (AdminDashboard §4.5).
export function OverviewCards() {
  const { t } = useI18n();
  const alerts = useOpenAlerts();
  const pending = usePendingAdjustments();
  const switches = useKillSwitches();
  const off = switches.data?.filter((s) => s.off);
  const cards = [
    { label: t("overview.openAlerts"), q: alerts, n: alerts.data?.length, to: "/alerts" },
    { label: t("overview.pending"), q: pending, n: pending.data?.length, to: "/adjustments" },
    { label: t("overview.switchesOff"), q: switches, n: off?.length, to: "/kill-switches" },
  ];
  const allClear = cards.every((c) => c.n === 0);
  return (
    <div className="grid gap-4">
      <div className="grid gap-4 sm:grid-cols-3">
        {cards.map((c) => (
          <Link key={c.to} to={c.to} className="rounded-card border border-line bg-surface p-4 hover:bg-raised">
            <div className="text-sm text-muted">{c.label}</div>
            {c.q.isPending ? (
              <Skeleton className="mt-2 h-8 w-16" />
            ) : (
              <div className={`num mt-1 text-3xl font-semibold ${c.n ? "text-red" : ""}`}>{c.n ?? "—"}</div>
            )}
          </Link>
        ))}
      </div>
      {allClear && <p className="text-green">{t("overview.allClear")}</p>}
    </div>
  );
}
