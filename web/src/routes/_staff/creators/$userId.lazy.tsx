import { createLazyFileRoute, Link } from "@tanstack/react-router";
import { createColumnHelper } from "@tanstack/react-table";
import { ChevronLeft } from "lucide-react";
import type { ReactNode } from "react";
import { DataTable, type features } from "../../../components/DataTable";
import { PageHeader } from "../../../components/PageHeader";
import { QueryState } from "../../../components/QueryState";
import { Card } from "../../../components/ui/card";
import { Skeleton } from "../../../components/ui/skeleton";
import { CreatorCashSection } from "../../../features/creator-cash/components/CreatorCashSection";
import { CreatorDisputes } from "../../../features/creator-disputes/components/CreatorDisputes";
import { type CreatorDetail, useCreator } from "../../../features/creators/api";
import { BasisPill, PayoutPill, TargetLine } from "../../../features/creators/components/CreatorTable";
import { foundingWindow } from "../../../features/creators/creators";
import { useCreatorsI18n as useI18n } from "../../../features/creators/i18n";
import { formatVientiane } from "../../../lib/dates";

export const Route = createLazyFileRoute("/_staff/creators/$userId")({ component: CreatorPage });

type Snapshot = CreatorDetail["history"][number];
const col = createColumnHelper<typeof features, Snapshot>();

// Read-only (intent 0041 req. 13): today's status, the Founding window, the last target check,
// payout readiness and every snapshot identity sent; creator cash of a month (intent 0042).
// Intents 0043-0046 add their sections here.
function CreatorPage() {
  const { t } = useI18n();
  const { userId } = Route.useParams();
  const q = useCreator(userId);
  const history = [
    col.accessor("version", {
      header: t("creators.version"),
      meta: { align: "right" },
      cell: (c) => <span className="num">{c.getValue()}</span>,
    }),
    col.accessor("effective_on", {
      header: t("creators.effectiveOn"),
      cell: (c) => <span className="mono">{c.getValue()}</span>,
    }),
    col.accessor("payout_ready", { header: t("creators.payoutReady"), cell: (c) => <PayoutPill ready={c.getValue()} /> }),
    col.display({
      id: "founding",
      header: t("creators.founding"),
      cell: (c) => foundingWindow(c.row.original.founding_from, c.row.original.founding_until) ?? "—",
    }),
    col.accessor("target", { header: t("creators.target"), cell: (c) => <TargetLine target={c.getValue()} /> }),
    col.accessor("occurred_at", { header: t("creators.occurredAt"), cell: (c) => formatVientiane(c.getValue()) }),
    col.accessor("received_at", { header: t("creators.receivedAt"), cell: (c) => formatVientiane(c.getValue()) }),
    col.accessor("event_id", {
      header: t("creators.eventId"),
      cell: (c) => <span className="mono text-xs">{c.getValue()}</span>,
    }),
  ];
  return (
    <>
      <Link to="/creators" className="inline-flex items-center gap-1 text-sm text-ink-2 hover:text-ink [&_svg]:size-4">
        <ChevronLeft aria-hidden />
        {t("nav.creators")}
      </Link>
      <QueryState query={q} skeleton={<Skeleton className="h-72 w-full rounded-card" />}>
        {(c) => (
          <>
            <PageHeader
              title={
                <span className="flex flex-wrap items-center gap-3">
                  {t("creators.detail")} <span className="mono">{c.user_id}</span> <BasisPill today={c.today} />
                </span>
              }
              subtitle={`${t("creators.version")} ${c.version} · ${t("creators.updated")} ${formatVientiane(c.updated_at)}`}
            />
            <Card className="grid gap-5">
              <p className="m-0 text-base font-semibold">
                {t(c.today.eligible ? "creators.earnsToday" : "creators.notEarningToday", { date: c.today.date })}
                {c.today.reason === "not_creator" && (
                  <span className="font-normal text-muted"> · {t("creators.notCreator")}</span>
                )}
              </p>
              <dl className="m-0 grid gap-x-6 gap-y-3 sm:grid-cols-[12rem_minmax(0,1fr)]">
                <Fact k={t("creators.founding")}>
                  {foundingWindow(c.founding_from, c.founding_until) ?? t("creators.notFounding")}
                </Fact>
                <Fact k={t("creators.target")}>
                  <TargetLine target={c.target} />
                </Fact>
                <Fact k={t("creators.payoutReady")}>
                  <span className="grid gap-1">
                    <span>
                      <PayoutPill ready={c.payout_ready} />
                      {c.payout_ready_first_at && (
                        <span className="text-sm text-muted">
                          {" "}
                          · {t("creators.payoutFirst")} {formatVientiane(c.payout_ready_first_at)}
                        </span>
                      )}
                    </span>
                    <span className="text-sm text-muted">{t("creators.payoutHelp")}</span>
                  </span>
                </Fact>
              </dl>
            </Card>
            <h2 className="m-0 text-lg font-semibold">{t("creators.history")}</h2>
            <DataTable label={t("creators.history")} columns={history} data={c.history} rowId={(s) => String(s.version)} />
            <CreatorCashSection userId={c.user_id} />
            <CreatorDisputes userId={c.user_id} />
          </>
        )}
      </QueryState>
    </>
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
