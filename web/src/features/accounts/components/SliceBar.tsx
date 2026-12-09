import { formatPoints } from "../../../lib/money";
import { useFundsI18n as useI18n } from "../../funds/i18n";

// Each slice's share of the balance; an empty account draws an empty track.
export function SliceBar({ slices, balance }: { slices: number[]; balance: number }) {
  const { t } = useI18n();
  return (
    <div className="flex h-4 w-full overflow-hidden rounded-pill bg-hover" role="img" aria-label={t("accounts.sliceBar")}>
      {balance > 0 &&
        slices.map((b, i) =>
          b > 0 ? (
            <span
              // biome-ignore lint/suspicious/noArrayIndexKey: a slice is its position
              key={i}
              title={`${t("accounts.slice")} ${i}: ${formatPoints(b)}`}
              className={i % 2 ? "bg-ink-2" : "bg-muted"}
              style={{ width: `${(b / balance) * 100}%` }}
            />
          ) : null,
        )}
    </div>
  );
}
