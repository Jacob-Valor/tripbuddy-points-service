import { Points } from "../../../components/MoneyCell";
import { formatVientiane } from "../../../lib/dates";
import { useI18n } from "../../../lib/i18n";
import { formatLAK, pointsToLAK } from "../../../lib/money";

export function WalletSummary({
  balance,
  locked,
  spendable,
  lastActivity,
}: {
  balance: number;
  locked: number;
  spendable: number;
  lastActivity?: string | null;
}) {
  const { t } = useI18n();
  const cells = [
    { label: t("wallet.balance"), v: balance },
    { label: t("wallet.locked"), v: locked },
    { label: t("wallet.spendable"), v: spendable },
  ];
  return (
    <div className="grid gap-4 sm:grid-cols-4">
      {cells.map((c) => (
        <div key={c.label} className="rounded-card border border-line bg-surface p-4">
          <div className="text-sm text-muted">{c.label}</div>
          <Points value={c.v} className="block text-left text-2xl font-semibold" />
          <div className="num text-left text-xs text-muted">{formatLAK(pointsToLAK(c.v))}</div>
        </div>
      ))}
      <div className="rounded-card border border-line bg-surface p-4">
        <div className="text-sm text-muted">{t("wallet.lastActivity")}</div>
        <div className="mt-1">{lastActivity ? formatVientiane(lastActivity) : "—"}</div>
      </div>
    </div>
  );
}
