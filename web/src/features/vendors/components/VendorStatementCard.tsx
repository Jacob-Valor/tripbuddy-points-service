import { useState } from "react";
import { Card, CardTitle } from "../../../components/ui/card";
import { formatVientiane } from "../../../lib/dates";
import { formatLAK } from "../../../lib/money";
import { type FundsKey, useFundsI18n as useI18n } from "../../funds/i18n";
import { statementStage, type VendorStatement, vendorStatementGap } from "../vendors";
import { CloseDisputeButton } from "./DisputeButtons";
import { PaymentDecisionDialog, type PaymentPick } from "./PaymentDecisionButtons";
import { PaymentTable } from "./PaymentTable";
import { DisputeStatusBadge, StageBadge } from "./VendorBadges";

type Total = "opening_lak" | "owed_lak" | "paid_lak" | "refunded_lak" | "closing_lak";
const TOTALS: { k: Total; label: FundsKey }[] = [
  { k: "opening_lak", label: "vendors.opening" },
  { k: "owed_lak", label: "vendors.owedMonth" },
  { k: "paid_lak", label: "vendors.paidMonth" },
  { k: "refunded_lak", label: "vendors.refundedMonth" },
  { k: "closing_lak", label: "vendors.closing" },
];

// The server's numbers are shown as they are; the on-screen check only flags a statement that does
// not add up (never corrects it).
export function VendorStatementCard({ s, now = new Date() }: { s: VendorStatement; now?: Date }) {
  const { t } = useI18n();
  const gap = vendorStatementGap(s);
  const [pick, setPick] = useState<PaymentPick | null>(null);
  return (
    <div className="grid gap-4">
      <Card className="grid gap-4">
        <div className="flex flex-wrap items-center gap-3">
          <StageBadge stage={statementStage(s, now)} />
          <span className="text-sm text-muted">
            {t("vendors.calendar", { ready: s.ready_on, disputes: s.disputes_by, pay: s.pay_by })}
          </span>
        </div>
        <p className="m-0 text-sm text-muted">
          {t("vendors.period", { from: formatVientiane(s.from), to: formatVientiane(s.to) })}
        </p>
        <table className="w-full max-w-md border-collapse text-base" aria-label={t("nav.vendors")}>
          <tbody>
            {TOTALS.map((l) => (
              <tr key={l.k} className="border-t border-line">
                <th scope="row" className="py-2 text-left font-normal text-ink-2">
                  {t(l.label, { n: s.owed_lines })}
                </th>
                <td className="num py-2 text-right font-semibold">{formatLAK(s[l.k])}</td>
              </tr>
            ))}
            <tr className="border-t border-line">
              <th scope="row" className="py-2 text-left font-normal text-ink-2">
                {t("vendors.held")}
              </th>
              <td className="num py-2 text-right">{formatLAK(s.held_lak)}</td>
            </tr>
            <tr className="border-t-2 border-line">
              <th scope="row" className="py-2 text-left font-semibold">
                {t("vendors.payableNow")}
              </th>
              <td className="num py-2 text-right text-lg font-bold">{formatLAK(s.payable_now_lak)}</td>
            </tr>
          </tbody>
        </table>
        {gap === 0 ? (
          <p className="m-0 text-sm text-green">{t("vendors.addsUp")}</p>
        ) : (
          <p role="alert" className="m-0 rounded-control border border-red/30 bg-red-bg p-3 text-sm font-semibold text-red">
            {t("vendors.gap", { n: formatLAK(gap) })}
          </p>
        )}
        {s.unposted_vouchers > 0 && (
          <p role="status" className="m-0 rounded-control border border-orange/30 bg-orange-bg p-3 text-sm text-orange">
            {t("vendors.unposted", { n: s.unposted_vouchers, lak: formatLAK(s.unposted_lak) })}
          </p>
        )}
      </Card>

      <Card className="grid gap-3">
        <CardTitle>{t("vendors.lines")}</CardTitle>
        {s.lines.length === 0 ? (
          <p className="m-0 text-sm text-muted">{t("vendors.noLines")}</p>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full min-w-[40rem] border-collapse text-sm" aria-label={t("vendors.lines")}>
              <thead>
                <tr className="text-left text-xs text-muted">
                  <th className="py-2">{t("vendors.voucher")}</th>
                  <th className="py-2">{t("vendors.receivedAt")}</th>
                  <th className="py-2 text-right">{t("vendors.bill")}</th>
                  <th className="py-2 text-right">{t("vendors.face")}</th>
                  <th className="py-2 text-right">{t("vendors.share")}</th>
                  <th className="py-2" />
                </tr>
              </thead>
              <tbody>
                {s.lines.map((l) => (
                  <tr key={l.voucher_id} className="border-t border-line">
                    <td className="py-2">
                      <code>#{l.voucher_id}</code> <span className="text-muted">{l.reward_id}</span>
                    </td>
                    <td className="py-2">{formatVientiane(l.received_at)}</td>
                    <td className="num py-2 text-right">{formatLAK(l.bill_amount_lak)}</td>
                    <td className="num py-2 text-right">{formatLAK(l.face_value_lak)}</td>
                    <td className="num py-2 text-right font-semibold">{formatLAK(l.share_lak)}</td>
                    <td className="py-2 text-right">
                      {l.open_dispute && <span className="text-orange">{t("vendors.disputed")}</span>}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Card>

      {s.disputes.length > 0 && (
        <Card className="grid gap-3">
          <CardTitle>{t("vendors.disputes")}</CardTitle>
          <ul className="m-0 grid list-none gap-3 p-0">
            {s.disputes.map((d) => (
              <li key={d.id} className="flex flex-wrap items-center gap-3 border-t border-line pt-3 text-sm">
                <DisputeStatusBadge d={d} />
                {d.voucher_id ? <code>#{d.voucher_id}</code> : null}
                <span className="num">{formatLAK(d.held_lak)}</span>
                <span className="min-w-0 flex-1">
                  {d.reason} ({d.opened_by} · {formatVientiane(d.opened_at)})
                  {d.resolution && (
                    <span className="block text-muted">
                      → {d.resolution} ({d.closed_by})
                    </span>
                  )}
                </span>
                <CloseDisputeButton d={d} />
              </li>
            ))}
          </ul>
        </Card>
      )}

      {s.payments.length > 0 && <PaymentTable rows={s.payments} label={t("vendors.payments")} onPick={setPick} />}
      {pick && <PaymentDecisionDialog pick={pick} onClose={() => setPick(null)} />}
    </div>
  );
}
