import { createLazyFileRoute, Link } from "@tanstack/react-router";
import { ChevronLeft } from "lucide-react";
import type { ReactNode } from "react";
import { CopyButton } from "../../../components/CopyButton";
import { Points } from "../../../components/MoneyCell";
import { PageHeader } from "../../../components/PageHeader";
import { QueryState } from "../../../components/QueryState";
import { Card } from "../../../components/ui/card";
import { Skeleton } from "../../../components/ui/skeleton";
import { useSettings } from "../../../features/auth/me";
import { useVoucher, useVoucherRefunds, type VoucherRefund } from "../../../features/vouchers/api";
import { RefundStatusBadge, VoucherStatusBadge } from "../../../features/vouchers/components/Badges";
import { UserLink, VendorLink } from "../../../features/vouchers/components/Links";
import { RefundDecisionButtons } from "../../../features/vouchers/components/RefundDecisionButtons";
import { RequestRefundButton } from "../../../features/vouchers/components/RequestRefundButton";
import { ScanTable } from "../../../features/vouchers/components/ScanTable";
import { useVoucherI18n as useI18n } from "../../../features/vouchers/i18n";
import { canRequestRefund, isMaskedCode, refundExpiresAt } from "../../../features/vouchers/status";
import { formatVientiane } from "../../../lib/dates";
import { formatLAK } from "../../../lib/money";

export const Route = createLazyFileRoute("/_staff/vouchers/$voucherId")({ component: VoucherPage });

function VoucherPage() {
  const { t } = useI18n();
  const { voucherId } = Route.useParams();
  const q = useVoucher(voucherId);
  const id = /^\d+$/.test(voucherId) ? Number(voucherId) : undefined;
  const refunds = useVoucherRefunds(undefined, id);
  return (
    <>
      <Link to="/vouchers" className="inline-flex items-center gap-1 text-sm text-ink-2 hover:text-ink [&_svg]:size-4">
        <ChevronLeft aria-hidden />
        {t("nav.vouchers")}
      </Link>
      <QueryState query={q} skeleton={<Skeleton className="h-72 w-full rounded-card" />}>
        {(v) => (
          <>
            <PageHeader
              title={
                <span className="flex flex-wrap items-center gap-3">
                  {t("vch.detail")} <span className="mono">#{v.id}</span> <VoucherStatusBadge status={v.status} />
                </span>
              }
              subtitle={`${t("vch.issuedAt")} ${formatVientiane(v.issued_at)} · ${t("vch.expiresAt")} ${formatVientiane(v.expires_at)}`}
              actions={refunds.data && canRequestRefund(v, refunds.data) && <RequestRefundButton v={v} />}
            />
            <Card>
              <dl className="m-0 grid gap-x-6 gap-y-3 sm:grid-cols-[10rem_minmax(0,1fr)]">
                <Fact k={t("vch.code")}>
                  <span className="inline-flex items-center gap-1">
                    <span className="mono">{v.code}</span>
                    {isMaskedCode(v.code) ? (
                      <span className="text-sm text-muted">{t("vch.codeMasked")}</span>
                    ) : (
                      <CopyButton value={v.code} label={t("vch.code")} />
                    )}
                  </span>
                </Fact>
                <Fact k={t("vch.owner")}>
                  <UserLink id={v.user_id} />
                </Fact>
                <Fact k={t("vch.vendor")}>
                  <VendorLink id={v.vendor_id} />
                </Fact>
                <Fact k={t("vch.reward")}>
                  <span className="mono">{v.reward_id}</span>
                </Fact>
                <Fact k={t("vch.cost")}>
                  <Points value={v.cost_points} /> {t("common.points")}
                </Fact>
                <Fact k={t("vch.face")}>
                  <span className="num">{formatLAK(v.face_value_lak)}</span> · {t("vch.minBill")}{" "}
                  <span className="num">{formatLAK(v.min_bill_lak)}</span>
                </Fact>
                <Fact k={t("vch.fundedBy")}>{v.funded_by}</Fact>
                {v.closed_at && <Fact k={t("vch.closedAt")}>{formatVientiane(v.closed_at)}</Fact>}
                {v.cancel_reason && <Fact k={t("vch.cancelReason")}>{v.cancel_reason}</Fact>}
                {v.bill_amount_lak != null && (
                  <Fact k={t("vch.bill")}>
                    <span className="num">{formatLAK(v.bill_amount_lak)}</span>
                  </Fact>
                )}
                <Fact k={t("vch.spendEntry")}>
                  <span className="mono">{v.spend_entry_id}</span>
                </Fact>
                {v.refund_entry_id != null && (
                  <Fact k={t("vch.refundEntry")}>
                    <span className="mono">{v.refund_entry_id}</span>
                  </Fact>
                )}
              </dl>
            </Card>
            <section className="grid gap-2">
              <h2 className="m-0 text-lg font-semibold">{t("vch.refund.forVoucher")}</h2>
              <QueryState query={refunds} skeleton={<Skeleton className="h-24 w-full rounded-card" />}>
                {(rows) =>
                  rows.length === 0 ? (
                    <p className="m-0 text-sm text-muted">{t("vch.refund.none")}</p>
                  ) : (
                    <div className="grid gap-3">
                      {rows.map((r) => (
                        <RefundCard key={r.id} r={r} />
                      ))}
                    </div>
                  )
                }
              </QueryState>
            </section>
            <section className="grid gap-2">
              <h2 className="m-0 text-lg font-semibold">{t("vch.scans")}</h2>
              {v.scans.length === 0 ? <p className="m-0 text-sm text-muted">{t("vch.noScans")}</p> : <ScanTable rows={v.scans} />}
            </section>
          </>
        )}
      </QueryState>
    </>
  );
}

function RefundCard({ r }: { r: VoucherRefund }) {
  const { t } = useI18n();
  const settings = useSettings();
  return (
    <Card className="grid gap-3">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <span className="flex flex-wrap items-center gap-2">
          <RefundStatusBadge status={r.status} />
          <span className="text-sm text-ink-2">
            {t("adj.requestedBy")} {r.requested_by} · {formatVientiane(r.requested_at)}
          </span>
        </span>
        <RefundDecisionButtons r={r} />
      </div>
      <dl className="m-0 grid gap-x-6 gap-y-2 sm:grid-cols-[10rem_minmax(0,1fr)]">
        <Fact k={t("ks.reason")}>{r.reason}</Fact>
        {r.decided_by ? (
          <>
            <Fact k={t("adj.decidedBy")}>
              {r.decided_by} · {formatVientiane(r.decided_at ?? "")}
            </Fact>
            {r.decision_reason && <Fact k={t("adj.decisionReason")}>{r.decision_reason}</Fact>}
            {r.refund_entry_id != null && (
              <Fact k={t("vch.refundEntry")}>
                <span className="mono">{r.refund_entry_id}</span>
              </Fact>
            )}
          </>
        ) : (
          settings && (
            <Fact k={t("adj.decision")}>
              {t("adj.expiresAt", { when: formatVientiane(refundExpiresAt(r, settings.approval_expiry_hours)) })}
            </Fact>
          )
        )}
      </dl>
    </Card>
  );
}

function Fact({ k, children }: { k: string; children: ReactNode }) {
  return (
    <div className="contents">
      <dt className="text-sm text-muted">{k}</dt>
      <dd className="m-0 text-base">{children}</dd>
    </div>
  );
}
