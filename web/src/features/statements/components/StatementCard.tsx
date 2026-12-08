import { Points } from "../../../components/MoneyCell";
import { Card } from "../../../components/ui/card";
import { formatVientiane } from "../../../lib/dates";
import { formatPoints } from "../../../lib/money";
import { type FundsKey as I18nKey, useFundsI18n as useI18n } from "../../funds/i18n";
import { type SponsorStatement, statementGap } from "../addsUp";

type Line = "opening_held" | "given" | "returned" | "redeemed" | "expired" | "taken_back" | "closing_held";

const LINES: { k: Line; label: I18nKey; sign: "" | "+" | "−" }[] = [
  { k: "opening_held", label: "statements.opening", sign: "" },
  { k: "given", label: "statements.given", sign: "+" },
  { k: "returned", label: "statements.returned", sign: "+" },
  { k: "redeemed", label: "statements.redeemed", sign: "−" },
  { k: "expired", label: "statements.expired", sign: "−" },
  { k: "taken_back", label: "statements.takenBack", sign: "−" },
  { k: "closing_held", label: "statements.closing", sign: "" },
];

export function StatementCard({ s }: { s: SponsorStatement }) {
  const { t } = useI18n();
  const gap = statementGap(s);
  return (
    <Card className="grid gap-4">
      <p className="m-0 text-sm text-muted">
        {t("statements.period", { from: formatVientiane(s.from), to: formatVientiane(s.to) })}
      </p>
      <table className="w-full max-w-md border-collapse text-base" aria-label={t("nav.statements")}>
        <tbody>
          {LINES.map((l) => (
            <tr key={l.k} className="border-t border-line">
              <th scope="row" className="py-2 text-left font-normal text-ink-2">
                {l.sign && <span aria-hidden>{l.sign} </span>}
                {t(l.label)}
              </th>
              <td className="py-2 text-right">
                <Points value={s[l.k]} />
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      {gap === 0 ? (
        <p className="m-0 text-sm text-green">{t("statements.addsUp")}</p>
      ) : (
        <p role="alert" className="m-0 rounded-control border border-red/30 bg-red-bg p-3 text-sm font-semibold text-red">
          {t("statements.gap", { n: formatPoints(gap) })}
        </p>
      )}
      <p className="m-0 text-sm text-muted">{t("statements.shadowNote")}</p>
    </Card>
  );
}
