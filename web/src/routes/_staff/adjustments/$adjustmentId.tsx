import { createFileRoute, Link } from "@tanstack/react-router";
import { Points } from "../../../components/MoneyCell";
import { PageHeader } from "../../../components/PageHeader";
import { Skeleton } from "../../../components/ui/skeleton";
import { useAdjustment } from "../../../features/adjustments/api";
import { DecisionButtons } from "../../../features/adjustments/components/DecisionButtons";
import { StatusBadge } from "../../../features/adjustments/components/StatusBadge";
import { formatVientiane } from "../../../lib/dates";
import { useI18n } from "../../../lib/i18n";
import { formatLAK, pointsToLAK } from "../../../lib/money";

export const Route = createFileRoute("/_staff/adjustments/$adjustmentId")({ component: AdjustmentDetail });

function AdjustmentDetail() {
  const { t } = useI18n();
  const { adjustmentId } = Route.useParams();
  const q = useAdjustment(adjustmentId);
  if (q.isPending) return <Skeleton className="h-40 w-full" />;
  if (q.isError || !q.data) return <p className="text-red">{String(q.error?.message ?? "")}</p>;
  const a = q.data;
  const rows: [string, React.ReactNode][] = [
    [
      t("adj.user"),
      <Link key="u" to="/wallets/$userId" params={{ userId: a.user_id }} className="underline">
        <code>{a.user_id}</code>
      </Link>,
    ],
    [
      t("common.points"),
      <span key="p">
        <Points value={a.amount} /> ({formatLAK(pointsToLAK(a.amount))})
      </span>,
    ],
    [t("ks.reason"), a.reason],
    [t("adj.requestedBy"), `${a.requested_by} · ${formatVientiane(a.requested_at)}`],
    [t("adj.secondPerson"), a.needs_approval ? t("adj.yes") : t("adj.no")],
    [t("ks.state"), <StatusBadge key="s" status={a.status} />],
    [t("adj.decidedBy"), a.decided_by ? `${a.decided_by} · ${formatVientiane(a.decided_at ?? "")}` : "—"],
    [t("adj.decisionReason"), a.decision_reason || "—"],
    [t("adj.entry"), a.entry_id ? `#${a.entry_id}` : "—"],
  ];
  return (
    <>
      <PageHeader title={t("adj.detail")} actions={<DecisionButtons a={a} />} />
      <dl className="grid max-w-2xl grid-cols-[12rem_1fr] gap-x-4 gap-y-2 rounded-card border border-line bg-surface p-4 text-sm">
        {rows.map(([k, v]) => (
          <div key={k} className="contents">
            <dt className="text-muted">{k}</dt>
            <dd>{v}</dd>
          </div>
        ))}
      </dl>
    </>
  );
}
