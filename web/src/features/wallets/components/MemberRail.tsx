import { Link } from "@tanstack/react-router";
import { Points } from "../../../components/MoneyCell";
import { Card, CardTitle } from "../../../components/ui/card";
import { Pill } from "../../../components/ui/pill";
import { Skeleton } from "../../../components/ui/skeleton";
import { formatVientiane } from "../../../lib/dates";
import { useI18n } from "../../../lib/i18n";
import { formatPoints, POINT_VALUE_LAK } from "../../../lib/money";
import { useAdjustments } from "../../adjustments/api";
import { APPROVAL_THRESHOLD } from "../../adjustments/schema";

// What needs attention for this member (their adjustments, from the server's user_id filter), and
// the rules staff are asked about most.
export function MemberRail({ userId }: { userId: string }) {
  const { t } = useI18n();
  const pending = useAdjustments("pending", userId);
  const approved = useAdjustments("approved", userId);
  const recent = approved.data?.slice(0, 3) ?? [];
  return (
    <div className="grid content-start gap-4">
      <Card className="grid gap-3">
        <CardTitle className="flex items-center justify-between">
          {t("wallet.waiting")}
          {(pending.data?.length ?? 0) > 0 && <Pill tone="warn">{pending.data?.length}</Pill>}
        </CardTitle>
        {pending.isPending ? (
          <Skeleton className="h-24 rounded-control" />
        ) : pending.isError ? (
          <p className="m-0 text-sm text-red">{t("query.error")}</p>
        ) : pending.data.length === 0 ? (
          <p className="m-0 text-sm text-muted">{t("wallet.noneWaiting")}</p>
        ) : (
          pending.data.map((a) => (
            <div key={a.id} className="grid gap-1.5 rounded-nested border border-line bg-raised p-3">
              <span className="flex items-baseline justify-between gap-2">
                {/* Not in the wallet yet: ink, not the green of a real gain. */}
                <Points value={a.amount} signed className="text-ink" />
                <Pill tone="warn">{t("adj.status.pending")}</Pill>
              </span>
              <span className="text-ink-2">{a.reason}</span>
              <small className="text-xs text-muted">
                {t("wallet.requestedBy", { who: a.requested_by, when: formatVientiane(a.requested_at) })}
              </small>
              <Link
                to="/adjustments/$adjustmentId"
                params={{ adjustmentId: a.id }}
                className="inline-flex min-h-6 items-center text-sm font-semibold underline underline-offset-4"
              >
                {t("wallet.review")}
              </Link>
            </div>
          ))
        )}
      </Card>

      {recent.length > 0 && (
        <Card className="grid gap-3">
          <CardTitle>{t("wallet.bucket.adjusted")}</CardTitle>
          {recent.map((a) => (
            <Link
              key={a.id}
              to="/adjustments/$adjustmentId"
              params={{ adjustmentId: a.id }}
              className="grid gap-1 rounded-nested border border-line bg-raised p-3 hover:bg-hover"
            >
              <span className="flex items-baseline justify-between gap-2">
                <Points value={a.amount} signed />
                <Pill tone="ok">{t("adj.status.approved")}</Pill>
              </span>
              <small className="text-xs text-muted">
                {a.reason} ·{" "}
                {t("wallet.decidedBy", { who: a.decided_by ?? "—", when: formatVientiane(a.decided_at ?? a.requested_at) })}
              </small>
            </Link>
          ))}
        </Card>
      )}

      <Card className="grid gap-3">
        <CardTitle>{t("wallet.rules")}</CardTitle>
        <dl className="m-0 grid grid-cols-[auto_1fr] gap-x-4 gap-y-2 text-sm">
          <dt className="text-muted">{t("wallet.rule.value")}</dt>
          <dd className="num m-0 text-right">{t("wallet.rule.valueText", { lak: POINT_VALUE_LAK })}</dd>
          <dt className="text-muted">{t("wallet.rule.lock")}</dt>
          <dd className="m-0 text-right">{t("wallet.rule.lockText")}</dd>
          <dt className="text-muted">{t("wallet.rule.second")}</dt>
          <dd className="num m-0 text-right">{t("wallet.rule.secondText", { n: formatPoints(APPROVAL_THRESHOLD) })}</dd>
        </dl>
      </Card>
    </div>
  );
}
