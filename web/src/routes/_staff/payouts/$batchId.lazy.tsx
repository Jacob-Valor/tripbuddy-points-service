import { createLazyFileRoute, Link } from "@tanstack/react-router";
import { ChevronLeft } from "lucide-react";
import { PageHeader } from "../../../components/PageHeader";
import { QueryState } from "../../../components/QueryState";
import { Card, CardTitle } from "../../../components/ui/card";
import { Skeleton } from "../../../components/ui/skeleton";
import { useBatch, useHolds } from "../../../features/payouts/api";
import { BatchDecision } from "../../../features/payouts/components/BatchDecision";
import { ExportCard } from "../../../features/payouts/components/ExportCard";
import { LineTable } from "../../../features/payouts/components/LineTable";
import { BatchStatusPill } from "../../../features/payouts/components/Pills";
import { usePayoutsI18n as useI18n } from "../../../features/payouts/i18n";
import { type Batch, progress } from "../../../features/payouts/payouts";
import { formatVientiane } from "../../../lib/dates";
import { formatLAK } from "../../../lib/money";

export const Route = createLazyFileRoute("/_staff/payouts/$batchId")({ component: BatchPage });

// One batch: approve (screen 2), the file (screen 3) and the transfer records (screen 4).
function BatchPage() {
  const { t } = useI18n();
  const { batchId } = Route.useParams();
  const batch = useBatch(batchId);
  return (
    <>
      <Link to="/payouts" className="inline-flex items-center gap-1 text-sm text-muted">
        <ChevronLeft aria-hidden className="size-4" />
        {t("pay.back")}
      </Link>
      <QueryState query={batch} skeleton={<Skeleton className="h-96 w-full rounded-card" />}>
        {(b) => <BatchView b={b} />}
      </QueryState>
    </>
  );
}

function BatchView({ b }: { b: Batch }) {
  const { t } = useI18n();
  const holds = useHolds();
  const held = new Set((holds.data?.holds ?? []).map((h) => h.user_id));
  const lines = b.lines ?? [];
  const p = progress(lines);
  return (
    <>
      <PageHeader
        title={
          <span className="flex flex-wrap items-center gap-3">
            {t("pay.batch", { id: b.id.slice(0, 8) })} <BatchStatusPill status={b.status} />
          </span>
        }
        subtitle={`${b.period_month} · ${t(`pay.kind.${b.kind}`)} · ${b.requested_by} · ${formatVientiane(b.requested_at)}${
          b.expires_at ? ` · ${t("pay.expires", { at: formatVientiane(b.expires_at) })}` : ""
        }`}
      />
      <Card className="grid gap-3">
        <div className="flex flex-wrap gap-6 text-sm">
          <span>
            {t("pay.lines")}: <span className="num font-semibold">{b.line_count}</span>
          </span>
          <span>
            {t("pay.total")}: <span className="num font-semibold">{formatLAK(b.total_lak)}</span>
          </span>
          {b.approved_total_lak !== null && (
            <span>
              {t("pay.approvedTotal")}: <span className="num font-semibold">{formatLAK(b.approved_total_lak)}</span> (
              {b.decided_by})
            </span>
          )}
        </div>
        <BatchDecision batch={b} />
      </Card>
      <ExportCard batch={b} />
      <Card className="grid gap-3">
        <CardTitle>{t("pay.record.title")}</CardTitle>
        <p className="m-0 text-sm">{t("pay.progress", p)}</p>
        <LineTable lines={lines} batch={b} held={held} />
      </Card>
    </>
  );
}
