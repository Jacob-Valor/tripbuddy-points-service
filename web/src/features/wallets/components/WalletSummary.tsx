import { Points } from "../../../components/MoneyCell";
import { cn } from "../../../lib/cn";
import { useI18n } from "../../../lib/i18n";
import { formatLAK, pointsToLAK } from "../../../lib/money";

// Spendable leads: it is what the member can use now. Server: locked = clamp(raw, 0, balance),
// spendable = balance − locked (ledger/service.go), so balance = spendable + locked (spec §9).
export function WalletSummary({ balance, locked, spendable }: { balance: number; locked: number; spendable: number }) {
  const { t } = useI18n();
  const cells = [
    { label: t("wallet.spendable"), help: t("wallet.spendableHelp"), v: spendable, lead: true },
    { label: t("wallet.locked"), help: t("wallet.lockedHelp"), v: locked, lead: false },
    { label: t("wallet.balance"), help: t("wallet.balanceHelp"), v: balance, lead: false },
  ];
  return (
    <div className="grid gap-4 sm:grid-cols-3">
      {cells.map((c) => (
        <div
          key={c.label}
          className={cn(
            "grid gap-1 rounded-card border bg-surface p-4 shadow-card md:p-5",
            c.lead ? "border-line-strong" : "border-line",
          )}
        >
          <span className="text-sm font-semibold text-ink-2">{c.label}</span>
          <Points value={c.v} className={cn("font-bold", c.lead ? "text-3xl" : "text-2xl")} />
          <span className="num text-sm text-muted">{formatLAK(pointsToLAK(c.v))}</span>
          <span className="text-xs text-muted">{c.help}</span>
        </div>
      ))}
    </div>
  );
}
